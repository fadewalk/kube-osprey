package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	crfake "sigs.k8s.io/controller-runtime/pkg/client/fake"
)

var mcpGPUToolNames = []string{
	"get_gpu_overview",
	"list_gpu_nodes",
	"get_gpu_queue",
	"get_gpu_diagnosis",
	"get_gpu_finops",
}

// TestGPUToolsRegisteredReadOnly pins the MCP invariants of the GPU surface:
// present, read-only, cluster-resolving, with valid schemas and authorization
// delegated to ai.RunTool.
func TestGPUToolsRegisteredReadOnly(t *testing.T) {
	defs := toolDefs()
	byName := map[string]toolDef{}
	for _, def := range defs {
		byName[def.name] = def
	}
	for _, name := range mcpGPUToolNames {
		def, ok := byName[name]
		if !ok {
			t.Fatalf("tool %q not registered in toolDefs()", name)
		}
		if !def.readOnly {
			t.Fatalf("tool %q must be marked read-only", name)
		}
		if !def.resolveCluster {
			t.Fatalf("tool %q must resolve the target cluster", name)
		}
		var schema map[string]any
		if err := json.Unmarshal([]byte(def.schema), &schema); err != nil {
			t.Fatalf("tool %q has invalid schema: %v", name, err)
		}
		if schema["type"] != "object" {
			t.Fatalf("tool %q schema type must be object", name)
		}
	}
}

// TestGPUToolsDelegateAuthorization proves the delegated path: a user without
// access to the target cluster is refused inside ai.RunTool.
func TestGPUToolsDelegateAuthorization(t *testing.T) {
	ctx := context.Background()
	for _, name := range mcpGPUToolNames {
		def := toolDefByName(t, name)
		tctx := &toolContext{
			user: noRoleUser("limited"),
			cs:   &cluster.ClientSet{Name: "mcp-gpu-denied"},
			cm:   &cluster.ClusterManager{},
		}
		// The MCP permission list is empty by design; denial must come from
		// ai.RunTool's cluster check, never from a missing check.
		perms, err := def.permissions(ctx, tctx, map[string]any{})
		if err != nil {
			t.Fatalf("permissions() error: %v", err)
		}
		if len(perms) != 0 {
			t.Fatalf("tool %q expected delegated permissions, got %#v", name, perms)
		}
		if _, err := def.run(ctx, tctx, map[string]any{}); err == nil || !strings.Contains(err.Error(), "forbidden") {
			t.Fatalf("run(%q) for user without cluster access = %v, want forbidden", name, err)
		}
	}
}

// TestGPUToolsDelegatedExecution drives the happy path through ai.RunTool.
func TestGPUToolsDelegatedExecution(t *testing.T) {
	gpuQty := resource.NewQuantity(4, resource.DecimalSI)
	cs := &cluster.ClientSet{
		Name: "mcp-gpu-allowed",
		K8sClient: &kube.K8sClient{
			Client: crfake.NewClientBuilder().
				WithScheme(kube.GetScheme()).
				WithObjects(&corev1.Node{
					ObjectMeta: metav1.ObjectMeta{Name: "gpu-a"},
					Status: corev1.NodeStatus{
						Capacity:    corev1.ResourceList{"nvidia.com/gpu": *gpuQty},
						Allocatable: corev1.ResourceList{"nvidia.com/gpu": *gpuQty},
						Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
					},
				}).
				Build(),
		},
	}
	tctx := &toolContext{
		user: model.User{
			Username: "admin",
			Roles: []common.Role{{
				Name:       "full-access",
				Clusters:   []string{"mcp-gpu-allowed"},
				Namespaces: []string{"*"},
				Resources:  []string{"*"},
				Verbs:      []string{"*"},
			}},
		},
		cs: cs,
		cm: &cluster.ClusterManager{},
	}
	ctx := context.Background()

	overview, err := toolDefByName(t, "get_gpu_overview").run(ctx, tctx, map[string]any{})
	if err != nil {
		t.Fatalf("get_gpu_overview run: %v", err)
	}
	if !strings.Contains(overview.(string), `"nodes":1`) {
		t.Fatalf("get_gpu_overview = %v, want one GPU node", overview)
	}

	nodes, err := toolDefByName(t, "list_gpu_nodes").run(ctx, tctx, map[string]any{"node": "gpu-a"})
	if err != nil {
		t.Fatalf("list_gpu_nodes run: %v", err)
	}
	if !strings.Contains(nodes.(string), `"name":"gpu-a"`) {
		t.Fatalf("list_gpu_nodes = %v, want node gpu-a", nodes)
	}

	finops, err := toolDefByName(t, "get_gpu_finops").run(ctx, tctx, map[string]any{})
	if err != nil {
		t.Fatalf("get_gpu_finops run: %v", err)
	}
	// No Prometheus client is configured, so the report must degrade instead
	// of erroring.
	if !strings.Contains(finops.(string), `"dcgmAvailable":false`) {
		t.Fatalf("get_gpu_finops = %v, want dcgmAvailable:false", finops)
	}
}
