package gpu

import (
	"context"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// gpuSnapshotTTL keeps repeat views of the GPU pages on one shared fetch
	// while staying short enough that a manual refresh sees live state.
	gpuSnapshotTTL = 12 * time.Second
	// gpuDiscoveryTTL covers REST-mapper discovery, which only changes when an
	// operator is installed or upgraded.
	gpuDiscoveryTTL = 15 * time.Second
)

// clusterSnapshot is the shared per-cluster view behind the GPU endpoints: one
// fetch of nodes, pods, events and scheduling state from which the overview,
// nodes, queue, scheduling and diagnosis responses are all derived. Callers
// must treat it as immutable.
type clusterSnapshot struct {
	cluster     string
	allNodes    []corev1.Node
	nodes       []NodeGPU
	nodesErr    error
	pods        []corev1.Pod
	gpuPods     []corev1.Pod
	podsErr     error
	events      []corev1.Event
	eventsErr   error
	queued      []QueuedPod
	queueErr    error
	scheduling  SchedulingReport
	workloads   map[string]*WorkloadRef
	generatedAt time.Time
}

// snapshotStore caches one clusterSnapshot per cluster. A singleflight group
// collapses concurrent misses into one fetch, so a burst of page views cannot
// stampede the cluster.
type snapshotStore struct {
	mu      sync.Mutex
	entries map[string]snapshotEntry
	group   singleflight.Group
	build   func(ctx context.Context, cs *cluster.ClientSet) *clusterSnapshot
}

type snapshotEntry struct {
	snap      *clusterSnapshot
	expiresAt time.Time
}

var snapshots = &snapshotStore{
	entries: make(map[string]snapshotEntry),
	build:   buildClusterSnapshot,
}

// snapshotFor returns the cached snapshot for a cluster, building one when the
// cache misses or expires. refresh bypasses a cache hit but still shares an
// in-flight build, which yields fresh data either way.
func snapshotFor(ctx context.Context, cs *cluster.ClientSet, refresh bool) *clusterSnapshot {
	if !refresh {
		if snap := snapshots.lookup(cs.Name); snap != nil {
			return snap
		}
	}
	v, _, _ := snapshots.group.Do(cs.Name, func() (interface{}, error) {
		if !refresh {
			if snap := snapshots.lookup(cs.Name); snap != nil {
				return snap, nil
			}
		}
		snap := snapshots.build(ctx, cs)
		// A canceled context produces a partial snapshot: serve it to this
		// caller but do not pin the bad data in the cache.
		if ctx.Err() == nil {
			snapshots.store(cs.Name, snap)
		}
		return snap, nil
	})
	return v.(*clusterSnapshot)
}

// invalidateSnapshot drops the cached snapshot for a cluster.
func invalidateSnapshot(clusterName string) {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	delete(snapshots.entries, clusterName)
}

func (s *snapshotStore) lookup(key string) *clusterSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		return nil
	}
	if time.Now().After(entry.expiresAt) {
		delete(s.entries, key)
		return nil
	}
	return entry.snap
}

func (s *snapshotStore) store(key string, snap *clusterSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Opportunistic sweep so clusters that disappear do not linger.
	now := time.Now()
	for k, entry := range s.entries {
		if now.After(entry.expiresAt) {
			delete(s.entries, k)
		}
	}
	s.entries[key] = snapshotEntry{snap: snap, expiresAt: now.Add(gpuSnapshotTTL)}
}

// wantsRefresh reports whether the request asked to bypass the snapshot cache.
func wantsRefresh(c *gin.Context) bool {
	return c.Query("refresh") == "true"
}

// buildClusterSnapshot fetches the raw cluster state once and derives every
// GPU view from it. Fetch failures are recorded per view on the snapshot
// instead of failing the whole build; handlers decide which view is fatal.
func buildClusterSnapshot(ctx context.Context, cs *cluster.ClientSet) *clusterSnapshot {
	snap := &clusterSnapshot{cluster: cs.Name, generatedAt: time.Now().UTC()}

	allNodes, err := listAllNodes(ctx, cs)
	if err != nil {
		snap.nodesErr = err
	} else {
		snap.allNodes = allNodes
	}
	pods, err := listPods(ctx, cs)
	if err != nil {
		snap.podsErr = err
	} else {
		snap.pods = pods
		snap.gpuPods = filterGPUPods(pods)
	}
	events, err := listEvents(ctx, cs)
	if err != nil {
		snap.eventsErr = err
	} else {
		snap.events = events
	}

	if snap.podsErr == nil {
		// One workload resolution covers the nodes, queue and diagnosis views:
		// every pod any of them attribute to a top-level owner requests a GPU,
		// and those are exactly the pods in gpuPods.
		snap.workloads = resolveWorkloads(ctx, cs, snap.gpuPods)
		snap.queued = collectQueue(ctx, cs, snap.pods, snap.workloads)
	} else {
		snap.queueErr = snap.podsErr
	}

	snap.scheduling = collectScheduling(ctx, cs)

	switch {
	case snap.nodesErr != nil:
	case !anyGPUNode(snap.allNodes):
		snap.nodes = []NodeGPU{}
	case snap.podsErr != nil:
		snap.nodesErr = snap.podsErr
	default:
		snap.nodes = buildNodeGPUs(snap.allNodes, snap.pods, snap.workloads)
	}
	return snap
}

// discoveryStore caches ServerGroups and ServerResourcesForGroupVersion
// responses per cluster behind a singleflight group, so scheduling and
// workload resolution stop hitting the discovery endpoint on every request.
type discoveryStore struct {
	mu        sync.Mutex
	groups    map[string]discoveryEntry
	resources map[string]discoveryEntry
	group     singleflight.Group
}

type discoveryEntry struct {
	value     interface{}
	expiresAt time.Time
}

var discoveryCache = &discoveryStore{
	groups:    make(map[string]discoveryEntry),
	resources: make(map[string]discoveryEntry),
}

// cachedServerGroups wraps Discovery().ServerGroups() with a short-TTL cache.
func cachedServerGroups(cs *cluster.ClientSet) (*metav1.APIGroupList, error) {
	key := "groups:" + cs.Name
	if v := discoveryCache.lookup(discoveryCache.groups, key); v != nil {
		return v.(*metav1.APIGroupList), nil
	}
	out, err, _ := discoveryCache.group.Do(key, func() (interface{}, error) {
		if v := discoveryCache.lookup(discoveryCache.groups, key); v != nil {
			return v, nil
		}
		groups, err := cs.K8sClient.ClientSet.Discovery().ServerGroups()
		if err != nil {
			return nil, err
		}
		discoveryCache.store(discoveryCache.groups, key, groups)
		return groups, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(*metav1.APIGroupList), nil
}

// cachedServerResources wraps Discovery().ServerResourcesForGroupVersion()
// with a short-TTL cache keyed by cluster and apiVersion.
func cachedServerResources(cs *cluster.ClientSet, apiVersion string) (*metav1.APIResourceList, error) {
	key := "resources:" + cs.Name + "/" + apiVersion
	if v := discoveryCache.lookup(discoveryCache.resources, key); v != nil {
		return v.(*metav1.APIResourceList), nil
	}
	out, err, _ := discoveryCache.group.Do(key, func() (interface{}, error) {
		if v := discoveryCache.lookup(discoveryCache.resources, key); v != nil {
			return v, nil
		}
		list, err := cs.K8sClient.ClientSet.Discovery().ServerResourcesForGroupVersion(apiVersion)
		if err != nil {
			return nil, err
		}
		discoveryCache.store(discoveryCache.resources, key, list)
		return list, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(*metav1.APIResourceList), nil
}

func (d *discoveryStore) lookup(m map[string]discoveryEntry, key string) interface{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	entry, ok := m[key]
	if !ok {
		return nil
	}
	if time.Now().After(entry.expiresAt) {
		delete(m, key)
		return nil
	}
	return entry.value
}

func (d *discoveryStore) store(m map[string]discoveryEntry, key string, value interface{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m[key] = discoveryEntry{value: value, expiresAt: time.Now().Add(gpuDiscoveryTTL)}
}
