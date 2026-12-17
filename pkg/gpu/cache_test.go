package gpu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	fakediscovery "k8s.io/client-go/discovery/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// listCountingClient counts typed List calls so tests can prove a request
// reuses one shared fetch instead of re-listing the cluster.
type listCountingClient struct {
	crclient.Client
	lists atomic.Int64
}

func (c *listCountingClient) List(ctx context.Context, list crclient.ObjectList, opts ...crclient.ListOption) error {
	c.lists.Add(1)
	return c.Client.List(ctx, list, opts...)
}

func snapshotTestCluster(name string, counting *listCountingClient) *cluster.ClientSet {
	return &cluster.ClientSet{
		Name:      name,
		K8sClient: &kube.K8sClient{Client: counting},
	}
}

func gpuQuantity(n int) resource.Quantity {
	return *resource.NewQuantity(int64(n), resource.DecimalSI)
}

func snapshotTestObjects() []crclient.Object {
	gpuNode := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "gpu-a"},
		Status: corev1.NodeStatus{
			Capacity:    corev1.ResourceList{"nvidia.com/gpu": gpuQuantity(4)},
			Allocatable: corev1.ResourceList{"nvidia.com/gpu": gpuQuantity(4)},
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
	cpuNode := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "cpu-b"},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
	running := gpuPod("gpu-a", "trainer-0", 1, "GPU-11111111-1111-1111-1111-111111111111")
	running.OwnerReferences = []metav1.OwnerReference{{
		APIVersion: "batch/v1", Kind: "Job", Name: "train-resnet-worker",
	}}
	pending := gpuPod("", "train-1", 4, "")
	pending.OwnerReferences = []metav1.OwnerReference{{
		APIVersion: "batch/v1", Kind: "Job", Name: "train-worker",
	}}
	pending.Status.Phase = corev1.PodPending
	pending.Status.Conditions = []corev1.PodCondition{{
		Type:    corev1.PodScheduled,
		Status:  corev1.ConditionFalse,
		Message: "0/1 nodes are available: 1 Insufficient nvidia.com/gpu.",
	}}
	event := &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: "evt-1", Namespace: "ml"},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: "ml", Name: "trainer-0"},
		Reason:         "NVLinkError",
		Message:        "NVLink error detected",
		Count:          2,
	}
	return []crclient.Object{gpuNode, cpuNode, &running, &pending, event}
}

func newSnapshotCountingClient() *listCountingClient {
	counting := &listCountingClient{}
	counting.Client = fake.NewClientBuilder().
		WithScheme(kube.GetScheme()).
		WithObjects(snapshotTestObjects()...).
		Build()
	return counting
}

func TestBuildClusterSnapshotDerivesAllViews(t *testing.T) {
	cs := snapshotTestCluster("snap-build", newSnapshotCountingClient())

	snap := buildClusterSnapshot(context.Background(), cs)

	if snap.nodesErr != nil || snap.podsErr != nil || snap.eventsErr != nil || snap.queueErr != nil {
		t.Fatalf("unexpected snapshot errors: nodes=%v pods=%v events=%v queue=%v",
			snap.nodesErr, snap.podsErr, snap.eventsErr, snap.queueErr)
	}
	if len(snap.allNodes) != 2 {
		t.Fatalf("allNodes = %d, want 2", len(snap.allNodes))
	}
	if len(snap.nodes) != 1 || snap.nodes[0].Name != "gpu-a" {
		t.Fatalf("nodes = %+v, want one gpu-a entry", snap.nodes)
	}
	if snap.nodes[0].Allocatable != 4 || snap.nodes[0].Allocated != 1 || snap.nodes[0].Free != 3 {
		t.Fatalf("gpu-a counters = %d/%d/%d, want 4/1/3",
			snap.nodes[0].Allocatable, snap.nodes[0].Allocated, snap.nodes[0].Free)
	}
	if len(snap.gpuPods) != 2 {
		t.Fatalf("gpuPods = %d, want 2", len(snap.gpuPods))
	}
	if len(snap.events) != 1 {
		t.Fatalf("events = %d, want 1", len(snap.events))
	}
	// The shared workload map must cover the running pod, the pending pod and
	// the queue entries alike.
	for _, key := range []string{"ml/trainer-0", "ml/train-1"} {
		if ref := snap.workloads[key]; ref == nil || ref.Kind != "Job" {
			t.Fatalf("workloads[%q] = %+v, want a Job ref", key, ref)
		}
	}
	if len(snap.queued) != 1 {
		t.Fatalf("queued = %d, want 1", len(snap.queued))
	}
	queued := snap.queued[0]
	if queued.Pod != "train-1" || queued.GPU != 4 || queued.Reason != ReasonInsufficientGPU {
		t.Fatalf("queued entry = %+v", queued)
	}
	if queued.Workload == nil || queued.Workload.Name != "train-worker" {
		t.Fatalf("queued workload = %+v, want Job/train-worker from the shared map", queued.Workload)
	}
	foundSchedulingNote := false
	for _, note := range snap.scheduling.Notes {
		if note == "dynamic client unavailable" {
			foundSchedulingNote = true
		}
	}
	if !foundSchedulingNote {
		t.Fatalf("scheduling notes = %v, want the degraded-client note", snap.scheduling.Notes)
	}
}

func TestSnapshotForCachesRefreshesAndCollapsesConcurrentMisses(t *testing.T) {
	original := snapshots.build
	t.Cleanup(func() {
		snapshots.build = original
		invalidateSnapshot("sf-cache")
	})
	invalidateSnapshot("sf-cache")

	var builds atomic.Int64
	snapshots.build = func(ctx context.Context, cs *cluster.ClientSet) *clusterSnapshot {
		builds.Add(1)
		time.Sleep(150 * time.Millisecond) // widen the in-flight window
		return &clusterSnapshot{cluster: cs.Name}
	}
	cs := &cluster.ClientSet{Name: "sf-cache"}

	// Cached path: one build, repeated reads.
	first := snapshotFor(context.Background(), cs, false)
	second := snapshotFor(context.Background(), cs, false)
	if builds.Load() != 1 {
		t.Fatalf("builds after two reads = %d, want 1", builds.Load())
	}
	if first != second {
		t.Fatal("cached read returned a different snapshot pointer")
	}

	// Concurrent misses share a single in-flight build.
	const readers = 8
	var wg sync.WaitGroup
	results := make([]*clusterSnapshot, readers)
	invalidateSnapshot("sf-cache")
	builds.Store(0)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = snapshotFor(context.Background(), cs, false)
		}(i)
	}
	wg.Wait()
	if got := builds.Load(); got != 1 {
		t.Fatalf("builds after %d concurrent misses = %d, want 1", readers, got)
	}
	for i, snap := range results {
		if snap != results[0] {
			t.Fatalf("reader %d got a different snapshot pointer", i)
		}
	}

	// refresh=true must bypass the cached entry.
	refreshed := snapshotFor(context.Background(), cs, true)
	if builds.Load() != 2 {
		t.Fatalf("builds after refresh = %d, want 2", builds.Load())
	}
	if refreshed == results[0] {
		t.Fatal("refresh returned the cached snapshot")
	}
}

func TestSnapshotStoreExpiresEntries(t *testing.T) {
	invalidateSnapshot("sf-expiry")
	t.Cleanup(func() { invalidateSnapshot("sf-expiry") })

	snapshots.store("sf-expiry", &clusterSnapshot{cluster: "sf-expiry"})
	if snapshots.lookup("sf-expiry") == nil {
		t.Fatal("expected a cached entry right after store")
	}
	snapshots.mu.Lock()
	entry := snapshots.entries["sf-expiry"]
	entry.expiresAt = time.Now().Add(-time.Second)
	snapshots.entries["sf-expiry"] = entry
	snapshots.mu.Unlock()
	if snapshots.lookup("sf-expiry") != nil {
		t.Fatal("expected the expired entry to be dropped")
	}
	if snapshots.lookup("never-stored") != nil {
		t.Fatal("lookup for a missing key must return nil")
	}
}

func gpuGinHandler(cs *cluster.ClientSet, call func(c *gin.Context)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("cluster", cs)
		c.Set("user", model.User{Username: "alice", Roles: []common.Role{{
			Name:       "gpu-reader",
			Clusters:   []string{cs.Name},
			Namespaces: []string{"*"},
			Resources:  []string{"*"},
			Verbs:      []string{"*"},
		}}})
		call(c)
	}
}

func serveGin(t *testing.T, handler gin.HandlerFunc, path string) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	router.GET("/gpu/:view", handler)
	request := httptest.NewRequest(http.MethodGet, path, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestGetDiagnosisListsClusterOncePerSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	counting := newSnapshotCountingClient()
	cs := snapshotTestCluster("diag-once", counting)
	invalidateSnapshot("diag-once")
	t.Cleanup(func() { invalidateSnapshot("diag-once") })

	handler := gpuGinHandler(cs, NewHandler().GetDiagnosis)

	response := serveGin(t, handler, "/gpu/diagnosis")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	if got := counting.lists.Load(); got != 3 {
		t.Fatalf("lists on first diagnosis = %d, want 3 (nodes+pods+events)", got)
	}
	var report DiagnosisReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("response is not a DiagnosisReport: %v", err)
	}
	if report.Cluster != "diag-once" {
		t.Fatalf("cluster = %q", report.Cluster)
	}
	if len(findingByCode(report.Findings, "workload_pending")) != 1 {
		t.Fatalf("workload_pending findings = %+v, want one for the pending pod", report.Findings)
	}
	if len(findingByCode(report.Findings, "hardware_event")) != 1 {
		t.Fatalf("hardware_event findings = %+v, want one for the NVLink event", report.Findings)
	}

	// A repeat view is served from the snapshot cache without re-listing.
	second := serveGin(t, handler, "/gpu/diagnosis")
	if second.Code != http.StatusOK {
		t.Fatalf("cached status = %d", second.Code)
	}
	if got := counting.lists.Load(); got != 3 {
		t.Fatalf("lists after cached diagnosis = %d, want 3", got)
	}
	var cached DiagnosisReport
	if err := json.Unmarshal(second.Body.Bytes(), &cached); err != nil {
		t.Fatalf("cached response is not a DiagnosisReport: %v", err)
	}
	if !cached.GeneratedAt.Equal(report.GeneratedAt) {
		t.Fatalf("cached GeneratedAt = %v, want the snapshot time %v", cached.GeneratedAt, report.GeneratedAt)
	}

	// refresh=true rebuilds the snapshot exactly once.
	refreshed := serveGin(t, handler, "/gpu/diagnosis?refresh=true")
	if refreshed.Code != http.StatusOK {
		t.Fatalf("refresh status = %d", refreshed.Code)
	}
	if got := counting.lists.Load(); got != 6 {
		t.Fatalf("lists after refresh = %d, want 6", got)
	}
}

func TestListQueueDoesNotMutateCachedSnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	counting := newSnapshotCountingClient()
	cs := snapshotTestCluster("queue-immutable", counting)
	invalidateSnapshot("queue-immutable")
	t.Cleanup(func() { invalidateSnapshot("queue-immutable") })

	handler := gpuGinHandler(cs, NewHandler().ListQueue)
	response := serveGin(t, handler, "/gpu/queue")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var report QueueReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("response is not a QueueReport: %v", err)
	}
	if report.Summary.PendingPods != 1 {
		t.Fatalf("summary = %+v, want one pending pod", report.Summary)
	}
	// buildQueueReport stamps GroupKey onto its input; the cached entries must
	// stay untouched so the next reader re-derives cleanly.
	snap := snapshots.lookup("queue-immutable")
	if snap == nil {
		t.Fatal("expected a cached snapshot")
	}
	if len(snap.queued) != 1 || snap.queued[0].GroupKey != "" {
		t.Fatalf("cached queued entry mutated: %+v", snap.queued)
	}
}

func TestCachedDiscoveryReusesResponses(t *testing.T) {
	clientset := k8sfake.NewSimpleClientset()
	cs := &cluster.ClientSet{
		Name:      "disc-test",
		K8sClient: &kube.K8sClient{ClientSet: clientset},
	}
	resources := []*metav1.APIResourceList{{
		GroupVersion: "kueue.x-k8s.io/v1beta1",
		APIResources: []metav1.APIResource{{Name: "clusterqueues", Kind: "ClusterQueue"}},
	}}
	fd := clientset.Discovery().(*fakediscovery.FakeDiscovery)
	fd.Resources = resources

	if got, ok := preferredGroupVersion(cs, kueueGroup); !ok || got != "kueue.x-k8s.io/v1beta1" {
		t.Fatalf("preferredGroupVersion() = %q %v, want kueue.x-k8s.io/v1beta1", got, ok)
	}
	gvr, err := resolveGVR(cs, "kueue.x-k8s.io/v1beta1", "ClusterQueue")
	if err != nil {
		t.Fatalf("resolveGVR() error = %v", err)
	}
	if gvr.Resource != "clusterqueues" {
		t.Fatalf("resolveGVR() resource = %q, want clusterqueues", gvr.Resource)
	}
	groups, err := cachedServerGroups(cs)
	if err != nil || len(groups.Groups) == 0 {
		t.Fatalf("cachedServerGroups() = %v, %v", groups, err)
	}

	// Empty the fake server: further reads must come from the cache.
	fd.Resources = nil
	if got, ok := preferredGroupVersion(cs, kueueGroup); !ok || got != "kueue.x-k8s.io/v1beta1" {
		t.Fatalf("cached preferredGroupVersion() = %q %v, want kueue.x-k8s.io/v1beta1", got, ok)
	}
	list, err := cachedServerResources(cs, "kueue.x-k8s.io/v1beta1")
	if err != nil || len(list.APIResources) != 1 {
		t.Fatalf("cached resources = %v, %v", list, err)
	}

	counts := discoveryActionCounts(clientset)
	if counts["group"] != 1 || counts["resource"] != 1 {
		t.Fatalf("discovery actions = %v, want one group and one resource hit", counts)
	}

	// Once the entries expire the reads go back to discovery.
	expireDiscoveryCache()
	fd.Resources = resources
	if _, err := cachedServerGroups(cs); err != nil {
		t.Fatalf("re-cachedServerGroups() error = %v", err)
	}
	if _, err := cachedServerResources(cs, "kueue.x-k8s.io/v1beta1"); err != nil {
		t.Fatalf("re-cachedServerResources() error = %v", err)
	}
	counts = discoveryActionCounts(clientset)
	if counts["group"] != 2 || counts["resource"] != 2 {
		t.Fatalf("discovery actions after expiry = %v, want two of each", counts)
	}
}

func expireDiscoveryCache() {
	discoveryCache.mu.Lock()
	defer discoveryCache.mu.Unlock()
	for _, m := range []map[string]discoveryEntry{discoveryCache.groups, discoveryCache.resources} {
		for key, entry := range m {
			entry.expiresAt = time.Now().Add(-time.Second)
			m[key] = entry
		}
	}
}

func discoveryActionCounts(clientset *k8sfake.Clientset) map[string]int {
	counts := map[string]int{}
	for _, action := range clientset.Actions() {
		counts[action.GetResource().Resource]++
	}
	return counts
}

func TestWantsRefresh(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := map[string]bool{
		"/gpu/nodes":               false,
		"/gpu/nodes?refresh=true":  true,
		"/gpu/nodes?refresh=1":     false,
		"/gpu/nodes?refresh=false": false,
	}
	for path, want := range cases {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		if got := wantsRefresh(c); got != want {
			t.Errorf("wantsRefresh(%q) = %v, want %v", path, got, want)
		}
	}
}
