package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	crfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
)

var gpuReadOnlyToolNames = []string{
	"get_gpu_overview",
	"list_gpu_nodes",
	"get_gpu_queue",
	"get_gpu_diagnosis",
	"get_gpu_finops",
}

func TestGPUToolsAreReadOnly(t *testing.T) {
	for _, name := range gpuReadOnlyToolNames {
		if _, ok := readOnlyTools[name]; !ok {
			t.Errorf("tool %q missing from readOnlyTools", name)
		}
		if IsPlanMutationTool(name) {
			t.Errorf("tool %q must not be a plan mutation tool", name)
		}
		if MutationTools[name] {
			t.Errorf("tool %q must not require mutation confirmation", name)
		}
	}
}

func TestGPUToolsAreRegisteredForAgent(t *testing.T) {
	defs := toolDefinitions(&cluster.ClientSet{Name: "gpu-defs"})
	registered := map[string]bool{}
	for _, def := range defs {
		registered[def.Name] = true
	}
	for _, name := range gpuReadOnlyToolNames {
		if !registered[name] {
			t.Errorf("tool %q missing from toolDefinitions", name)
		}
	}
}

func TestGPUToolPermissionsRequireClusterAccess(t *testing.T) {
	ctx := context.Background()
	cs := &cluster.ClientSet{Name: "gpu-auth"}

	for _, name := range gpuReadOnlyToolNames {
		perms, err := requiredToolPermissions(ctx, cs, name, map[string]interface{}{})
		if err != nil {
			t.Fatalf("requiredToolPermissions(%q): %v", name, err)
		}
		if len(perms) != 1 || !perms[0].ClusterOnly {
			t.Fatalf("requiredToolPermissions(%q) = %#v, want one cluster-only permission", name, perms)
		}
	}

	clusterAdmin := model.User{
		Username: "gpu-admin",
		Roles: []common.Role{{
			Name:       "gpu-admin",
			Clusters:   []string{"gpu-auth"},
			Namespaces: []string{"*"},
			Resources:  []string{"*"},
			Verbs:      []string{"*"},
		}},
	}
	if err := AuthorizeToolForUser(ctx, cs, clusterAdmin, "get_gpu_overview", map[string]interface{}{}); err != nil {
		t.Fatalf("cluster-scoped admin must pass: %v", err)
	}

	otherClusterOnly := model.User{
		Username: "elsewhere",
		Roles: []common.Role{{
			Name:       "other",
			Clusters:   []string{"cluster-b"},
			Namespaces: []string{"*"},
			Resources:  []string{"*"},
			Verbs:      []string{"*"},
		}},
	}
	for _, name := range gpuReadOnlyToolNames {
		err := AuthorizeToolForUser(ctx, cs, otherClusterOnly, name, map[string]interface{}{})
		if err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Fatalf("AuthorizeToolForUser(%q) for a user without cluster access = %v, want forbidden", name, err)
		}
		// RunTool is the MCP surface; the same denial must apply there.
		if _, err := RunTool(ctx, cs, otherClusterOnly, name, map[string]interface{}{}); err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Fatalf("RunTool(%q) for a user without cluster access = %v, want forbidden", name, err)
		}
	}
}

func gpuTestNode(name string) *corev1.Node {
	gpuQty := resource.NewQuantity(4, resource.DecimalSI)
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{
			Capacity:    corev1.ResourceList{"nvidia.com/gpu": *gpuQty},
			Allocatable: corev1.ResourceList{"nvidia.com/gpu": *gpuQty},
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
}

func crashLoopGPUPod(node, namespace, name string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: corev1.PodSpec{
			NodeName: node,
			Containers: []corev1.Container{{
				Name: "train",
				Resources: corev1.ResourceRequirements{
					Limits: corev1.ResourceList{"nvidia.com/gpu": *resource.NewQuantity(1, resource.DecimalSI)},
				},
			}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{{
				Name:         "train",
				RestartCount: 3,
				State: corev1.ContainerState{
					Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off 5m0s restarting failed container"},
				},
			}},
		},
	}
}

// gpuToolTestCluster builds a client set whose snapshot has one 4-card GPU
// node running one crash-looping GPU pod. clientSet is the typed client used
// only for pod log fetches; nil disables log fetching entirely.
func gpuToolTestCluster(name string, clientSet kubernetes.Interface) *cluster.ClientSet {
	return &cluster.ClientSet{
		Name: name,
		K8sClient: &kube.K8sClient{
			Client: crfake.NewClientBuilder().
				WithScheme(kube.GetScheme()).
				WithObjects(gpuTestNode("gpu-a"), crashLoopGPUPod("gpu-a", "ml", "trainer-0")).
				Build(),
			ClientSet: clientSet,
		},
	}
}

func TestExecuteGetGPUOverview(t *testing.T) {
	cs := gpuToolTestCluster("gpu-tool-overview", nil)
	content, isError := executeGetGPUOverview(context.Background(), cs)
	if isError {
		t.Fatalf("overview failed: %s", content)
	}
	for _, want := range []string{`"nodes":1`, `"capacity":4`} {
		if !strings.Contains(content, want) {
			t.Fatalf("overview = %s, want it to contain %s", content, want)
		}
	}
}

func TestExecuteListGPUNodesFiltering(t *testing.T) {
	cs := gpuToolTestCluster("gpu-tool-nodes", nil)
	ctx := context.Background()

	content, isError := executeListGPUNodes(ctx, cs, map[string]interface{}{})
	if isError {
		t.Fatalf("unfiltered listing failed: %s", content)
	}
	if !strings.Contains(content, `"count":1`) || !strings.Contains(content, `"name":"gpu-a"`) {
		t.Fatalf("unfiltered listing = %s, want one gpu-a node", content)
	}

	content, isError = executeListGPUNodes(ctx, cs, map[string]interface{}{"pod": "trainer-0"})
	if isError {
		t.Fatalf("pod-filtered listing failed: %s", content)
	}
	if !strings.Contains(content, `"count":1`) {
		t.Fatalf("pod-filtered listing = %s, want the node holding trainer-0", content)
	}

	content, isError = executeListGPUNodes(ctx, cs, map[string]interface{}{"pod": "unknown-pod"})
	if isError {
		t.Fatalf("empty listing failed: %s", content)
	}
	if !strings.Contains(content, `"count":0`) {
		t.Fatalf("unknown pod filter = %s, want zero nodes", content)
	}
}

func TestExecuteGetGPUFinOpsDegradesWithoutPrometheus(t *testing.T) {
	cs := gpuToolTestCluster("gpu-tool-finops", nil)
	content, isError := executeGetGPUFinOps(context.Background(), cs, map[string]interface{}{})
	if isError {
		t.Fatalf("finops without prometheus must degrade, got error: %s", content)
	}
	if !strings.Contains(content, `"dcgmAvailable":false`) {
		t.Fatalf("finops = %s, want dcgmAvailable:false", content)
	}
	if !strings.Contains(content, `"window":"1h"`) || !strings.Contains(content, `"utilThresholdPct":15`) {
		t.Fatalf("finops = %s, want default window 1h and threshold 15", content)
	}

	content, isError = executeGetGPUFinOps(context.Background(), cs, map[string]interface{}{"window": "bogus"})
	if !isError {
		t.Fatalf("unsupported window must be rejected, got: %s", content)
	}
}

func TestExecuteGetGPUDiagnosisPerUserLogGating(t *testing.T) {
	var logHits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/log") {
			logHits.Add(1)
			_, _ = w.Write([]byte("CUDA error: out of memory at kernel launch"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	clientSet, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatalf("create kubernetes client: %v", err)
	}
	cs := gpuToolTestCluster("gpu-tool-diagnosis", clientSet)
	ctx := context.Background()

	clusterOnly := model.User{
		Username: "no-logs",
		Roles: []common.Role{{
			Name:       "cluster-only",
			Clusters:   []string{"gpu-tool-diagnosis"},
			Namespaces: []string{"*"},
			Resources:  []string{"nodes"},
			Verbs:      []string{"get"},
		}},
	}
	content, err := RunTool(ctx, cs, clusterOnly, "get_gpu_diagnosis", map[string]interface{}{})
	if err != nil {
		t.Fatalf("diagnosis for cluster-only user failed: %v", err)
	}
	if got := logHits.Load(); got != 0 {
		t.Fatalf("user without pods/log triggered %d pod log API calls, want 0", got)
	}
	if !strings.Contains(content, "CrashLoopBackOff") && !strings.Contains(content, "crash") {
		t.Fatalf("diagnosis = %.300s..., want the crash-loop finding to survive without log access", content)
	}

	withLogs := model.User{
		Username: "log-reader",
		Roles: []common.Role{{
			Name:       "log-reader",
			Clusters:   []string{"gpu-tool-diagnosis"},
			Namespaces: []string{"ml"},
			Resources:  []string{"pods"},
			Verbs:      []string{"log"},
		}},
	}
	if _, err := RunTool(ctx, cs, withLogs, "get_gpu_diagnosis", map[string]interface{}{}); err != nil {
		t.Fatalf("diagnosis for pods/log user failed: %v", err)
	}
	if got := logHits.Load(); got == 0 {
		t.Fatal("user with pods/log in namespace ml must trigger the pod log API")
	}
}
