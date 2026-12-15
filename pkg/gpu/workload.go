package gpu

import (
	"context"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// maxOwnerDepth bounds the walk up the owner chain. Real chains are short —
// Pod -> ReplicaSet -> Deployment, Pod -> Job -> JobSet — so anything deeper is
// either a controller loop or a CRD nesting we do not need to resolve.
const maxOwnerDepth = 4

// gvkRef identifies a kind without pinning its version: a cluster may serve
// kubeflow.org/v1 while another serves kubeflow.org/v1beta1, and the owner
// reference always tells us which one to ask for.
type gvkRef struct {
	group string
	kind  string
}

// objectRef is one candidate object in the owner graph.
type objectRef struct {
	group     string
	kind      string
	namespace string
	name      string
}

// workloadIndex caches the owner list of every object we had to look up.
// A present-but-empty slice means "we asked, the object has no owner"; a missing
// key means "we never asked".
type workloadIndex struct {
	owners map[objectRef][]metav1.OwnerReference
	// seen marks objects whose lookup finished, so a re-list never happens.
	seen map[objectRef]bool
}

// resolveWorkloads maps "namespace/pod" to the top-level object that owns it.
//
// Extended resources only tell us a pod holds cards; they never say which
// training run the pod belongs to. Walking owner references turns forty
// indistinguishable replicas into "PyTorchJob/train-resnet", which is the name
// people actually use on a call. The walk goes through CRDs on purpose: Kubeflow,
// KubeRay and JobSet all put the run at the top of the chain, not in the pod.
func resolveWorkloads(ctx context.Context, cs *cluster.ClientSet, pods []corev1.Pod) map[string]*WorkloadRef {
	out := make(map[string]*WorkloadRef, len(pods))
	if len(pods) == 0 {
		return out
	}

	index := &workloadIndex{
		owners: make(map[objectRef][]metav1.OwnerReference, len(pods)),
		seen:   make(map[objectRef]bool, len(pods)),
	}

	// Layer by layer: each pass resolves one hop for every pod still climbing.
	// Grouping by kind keeps the API cost at "one list per kind per namespace"
	// instead of "one get per pod".
	frontier := make(map[objectRef]string, len(pods))
	for i := range pods {
		for _, ref := range pods[i].OwnerReferences {
			obj := objectRef{
				group:     groupOf(ref.APIVersion),
				kind:      ref.Kind,
				namespace: pods[i].Namespace,
				name:      ref.Name,
			}
			frontier[obj] = ref.APIVersion
		}
	}

	for depth := 0; depth < maxOwnerDepth && len(frontier) > 0; depth++ {
		next := make(map[objectRef]string)
		for _, apiVersion := range distinctVersions(frontier) {
			batch := make(map[objectRef]bool)
			for obj, version := range frontier {
				if version == apiVersion {
					batch[obj] = true
				}
			}
			index.load(ctx, cs, apiVersion, batch)
		}
		for obj := range frontier {
			for _, owner := range index.owners[obj] {
				parent := objectRef{
					group:     groupOf(owner.APIVersion),
					kind:      owner.Kind,
					namespace: obj.namespace,
					name:      owner.Name,
				}
				if index.seen[parent] {
					continue
				}
				next[parent] = owner.APIVersion
			}
		}
		frontier = next
	}

	for i := range pods {
		pod := &pods[i]
		out[pod.Namespace+"/"+pod.Name] = index.walk(pod)
	}
	return out
}

// load resolves one (apiVersion) batch. Every kind here is read through the
// dynamic client, so the same code path covers built-in objects and CRDs.
func (x *workloadIndex) load(ctx context.Context, cs *cluster.ClientSet, apiVersion string, objs map[objectRef]bool) {
	if cs == nil || cs.DynamicClient == nil {
		for obj := range objs {
			x.seen[obj] = true
		}
		return
	}
	byKind := make(map[string]map[string]map[objectRef]bool)
	for obj := range objs {
		if x.seen[obj] {
			continue
		}
		if byKind[obj.kind] == nil {
			byKind[obj.kind] = make(map[string]map[objectRef]bool)
		}
		if byKind[obj.kind][obj.namespace] == nil {
			byKind[obj.kind][obj.namespace] = make(map[objectRef]bool)
		}
		byKind[obj.kind][obj.namespace][obj] = true
	}

	for kind, perNamespace := range byKind {
		gvr, err := resolveGVR(cs, apiVersion, kind)
		if err != nil {
			for _, group := range perNamespace {
				for obj := range group {
					x.seen[obj] = true
				}
			}
			continue
		}
		for namespace, wanted := range perNamespace {
			list, err := cs.DynamicClient.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				// Missing CRD or no RBAC: record the miss, never fail the page.
				for obj := range wanted {
					x.seen[obj] = true
				}
				continue
			}
			found := make(map[objectRef]bool, len(list.Items))
			for i := range list.Items {
				item := &list.Items[i]
				obj := objectRef{group: gvr.Group, kind: kind, namespace: namespace, name: item.GetName()}
				x.owners[obj] = item.GetOwnerReferences()
				x.seen[obj] = true
				found[obj] = true
			}
			for obj := range wanted {
				if !found[obj] {
					x.seen[obj] = true
				}
			}
		}
	}
}

// walk climbs from the pod to the last object it can prove exists.
func (x *workloadIndex) walk(pod *corev1.Pod) *WorkloadRef {
	if len(pod.OwnerReferences) == 0 {
		return &WorkloadRef{Kind: "Pod", Name: pod.Name, Namespace: pod.Namespace}
	}

	chain := make([]string, 0, maxOwnerDepth)
	var best *WorkloadRef
	current := pod.OwnerReferences[0]
	namespace := pod.Namespace

	for depth := 0; depth < maxOwnerDepth; depth++ {
		chain = append(chain, current.Kind+"/"+current.Name)
		best = &WorkloadRef{
			Kind:      current.Kind,
			Name:      current.Name,
			Namespace: namespace,
			Group:     groupOf(current.APIVersion),
		}
		obj := objectRef{
			group:     groupOf(current.APIVersion),
			kind:      current.Kind,
			namespace: namespace,
			name:      current.Name,
		}
		owners := x.owners[obj]
		if len(owners) == 0 {
			break
		}
		current = owners[0]
	}
	best.Chain = chain
	return best
}

// resolveGVR asks discovery which resource name holds a kind, because pluralising
// "InferenceService" by hand gets it wrong often enough to matter.
func resolveGVR(cs *cluster.ClientSet, apiVersion, kind string) (schema.GroupVersionResource, error) {
	list, err := cs.K8sClient.ClientSet.Discovery().ServerResourcesForGroupVersion(apiVersion)
	if err != nil {
		return schema.GroupVersionResource{}, err
	}
	group, version := "", apiVersion
	if parts := strings.SplitN(apiVersion, "/", 2); len(parts) == 2 {
		group, version = parts[0], parts[1]
	}
	for i := range list.APIResources {
		resource := &list.APIResources[i]
		if resource.Kind != kind || strings.Contains(resource.Name, "/") {
			continue
		}
		return schema.GroupVersionResource{Group: group, Version: version, Resource: resource.Name}, nil
	}
	return schema.GroupVersionResource{}, ErrKindNotFound
}

// ErrKindNotFound is returned when discovery has no such kind, which is normal
// on clusters that simply do not run that operator.
var ErrKindNotFound = errKindNotFound{}

type errKindNotFound struct{}

func (errKindNotFound) Error() string { return "kind not found in discovery" }

func distinctVersions(objs map[objectRef]string) []string {
	seen := make(map[string]bool, len(objs))
	out := make([]string, 0, len(objs))
	for _, version := range objs {
		if seen[version] {
			continue
		}
		seen[version] = true
		out = append(out, version)
	}
	return out
}

func groupOf(apiVersion string) string {
	if parts := strings.SplitN(apiVersion, "/", 2); len(parts) == 2 {
		return parts[0]
	}
	return ""
}
