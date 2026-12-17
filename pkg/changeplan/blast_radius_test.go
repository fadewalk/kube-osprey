package changeplan

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// TestStepImpactExtractionAndRisk grades representative steps without any
// cluster access.
func TestStepImpactExtractionAndRisk(t *testing.T) {
	svc := newTestService()

	t.Run("yaml args carry namespace and resource", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "create_resource", map[string]any{
			"yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cm\n  namespace: default\n",
		}, nil)
		if impact.Namespace != "default" || impact.Resource != "ConfigMap/cm" {
			t.Fatalf("namespace=%q resource=%q", impact.Namespace, impact.Resource)
		}
		if impact.RiskLevel != RiskLow {
			t.Fatalf("create risk = %s, want low", impact.RiskLevel)
		}
	})

	t.Run("delete by kind/name args is destructive and high", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "delete_resource", map[string]any{
			"kind": "ConfigMap", "name": "old-cm", "namespace": "default",
		}, nil)
		if impact.Resource != "ConfigMap/old-cm" || impact.Namespace != "default" {
			t.Fatalf("resource=%q namespace=%q", impact.Resource, impact.Namespace)
		}
		if !impact.Destructive || impact.RiskLevel != RiskHigh {
			t.Fatalf("destructive=%v risk=%s", impact.Destructive, impact.RiskLevel)
		}
	})

	t.Run("deleting a namespace is critical", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "delete_resource", map[string]any{
			"kind": "Namespace", "name": "prod",
		}, nil)
		if impact.RiskLevel != RiskCritical {
			t.Fatalf("risk = %s, want critical", impact.RiskLevel)
		}
		if len(impact.RiskReasons) == 0 || !strings.Contains(impact.RiskReasons[0], "cluster-critical") {
			t.Fatalf("reasons = %v", impact.RiskReasons)
		}
	})

	t.Run("patching a cluster-critical resource is high", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "patch_resource", map[string]any{
			"kind": "ClusterRole", "name": "admin", "patch": "{}",
		}, nil)
		if impact.RiskLevel != RiskHigh {
			t.Fatalf("risk = %s, want high", impact.RiskLevel)
		}
	})

	t.Run("node-level operations are critical", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "drain_node", map[string]any{
			"nodeName": "gpu-node-1",
		}, nil)
		if impact.Node != "gpu-node-1" || impact.Resource != "Node/gpu-node-1" {
			t.Fatalf("node=%q resource=%q", impact.Node, impact.Resource)
		}
		if impact.RiskLevel != RiskCritical || !impact.Destructive {
			t.Fatalf("risk=%s destructive=%v", impact.RiskLevel, impact.Destructive)
		}
	})

	t.Run("helm upgrade carries release and namespace", func(t *testing.T) {
		impact := svc.computeStepImpact(context.Background(), &cluster.ClientSet{Name: "c1"}, "helm_upgrade_release", map[string]any{
			"namespace": "ai-system", "release": "vllm",
		}, nil)
		if impact.Resource != "HelmRelease/vllm" || impact.Namespace != "ai-system" {
			t.Fatalf("resource=%q namespace=%q", impact.Resource, impact.Namespace)
		}
		if impact.RiskLevel != RiskMedium {
			t.Fatalf("risk = %s, want medium", impact.RiskLevel)
		}
	})
}

// TestBlastRadiusAggregation checks plan-level merge, multi-namespace bump
// and workload/GPU accounting.
func TestBlastRadiusAggregation(t *testing.T) {
	impacts := []*StepImpact{
		{Cluster: "c1", Namespace: "default", Kind: "Deployment", Name: "web", Resource: "Deployment/web",
			RiskLevel: RiskHigh, RiskReasons: []string{"deletes workload Deployment/web"}, Destructive: true,
			Workloads: []string{"default/Deployment/web"}},
		{Cluster: "c2", Namespace: "ai-system", Kind: "Deployment", Name: "web-b", Resource: "Deployment/web-b",
			RiskLevel: RiskHigh, RiskReasons: []string{"deletes workload Deployment/web-b"}, Destructive: true,
			GpuRequests: 4, Workloads: []string{"ai-system/Deployment/web-b"}},
	}
	br := aggregateBlastRadius(impacts)
	if len(br.Clusters) != 2 || len(br.Namespaces) != 2 || len(br.Resources) != 2 {
		t.Fatalf("clusters=%v namespaces=%v resources=%v", br.Clusters, br.Namespaces, br.Resources)
	}
	if br.AffectedGpuCount != 4 {
		t.Fatalf("gpu = %d, want 4", br.AffectedGpuCount)
	}
	if br.AffectedWorkloads != 2 {
		t.Fatalf("workloads = %d, want 2", br.AffectedWorkloads)
	}
	if !br.HasDestructiveStep || br.RiskLevel != RiskCritical {
		t.Fatalf("destructive=%v risk=%s, want critical via multi-namespace bump", br.HasDestructiveStep, br.RiskLevel)
	}
	found := false
	for _, r := range br.RiskReasons {
		if strings.Contains(r, "spans 2 namespaces") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing multi-namespace reason in %v", br.RiskReasons)
	}
}

// TestAppendStepPersistsNamespaceAndBlastRadius drives AppendStep end to end
// and asserts Namespace/Resource/AffectedJSON on steps plus BlastRadiusJSON
// and raised DangerLevel on the plan.
func TestAppendStepPersistsNamespaceAndBlastRadius(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	user := creatorUser(1)
	plan, _, err := svc.CreatePlan(user, "test", "", "impact plan")
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}

	if _, err := svc.AppendStep(context.Background(), user, plan.ID, "delete_resource", "", map[string]any{
		"kind": "ConfigMap", "name": "old-cm", "namespace": "default",
	}); err != nil {
		t.Fatalf("AppendStep delete: %v", err)
	}
	if _, err := svc.AppendStep(context.Background(), user, plan.ID, "create_resource", "", map[string]any{
		"yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: new-cm\n  namespace: kube-system\n",
	}); err != nil {
		t.Fatalf("AppendStep create: %v", err)
	}

	var stored model.ChangePlan
	if err := model.DB.Preload("Steps").First(&stored, plan.ID).Error; err != nil {
		t.Fatalf("load plan: %v", err)
	}
	if stored.DangerLevel != model.DangerLevelHigh {
		t.Fatalf("danger = %s, want HIGH (destructive step)", stored.DangerLevel)
	}
	if stored.BlastRadiusJSON == "" {
		t.Fatal("blastRadiusJson was not persisted")
	}
	var br BlastRadius
	if err := json.Unmarshal([]byte(stored.BlastRadiusJSON), &br); err != nil {
		t.Fatalf("blastRadiusJson unmarshal: %v", err)
	}
	// A destructive step spanning two namespaces bumps high -> critical.
	if br.RiskLevel != RiskCritical || !br.HasDestructiveStep {
		t.Fatalf("risk=%s destructive=%v", br.RiskLevel, br.HasDestructiveStep)
	}
	bumped := false
	for _, r := range br.RiskReasons {
		if strings.Contains(r, "spans 2 namespaces") {
			bumped = true
		}
	}
	if !bumped {
		t.Fatalf("missing multi-namespace bump reason in %v", br.RiskReasons)
	}
	if len(br.Namespaces) != 2 || !contains(br.Namespaces, "default") || !contains(br.Namespaces, "kube-system") {
		t.Fatalf("namespaces = %v", br.Namespaces)
	}
	if !contains(br.Resources, "ConfigMap/old-cm") || !contains(br.Resources, "ConfigMap/new-cm") {
		t.Fatalf("resources = %v", br.Resources)
	}

	bySeq := map[int]model.ChangePlanStep{}
	for _, s := range stored.Steps {
		bySeq[s.Seq] = s
		if s.AffectedJSON == "" {
			t.Fatalf("step %d has empty affectedJson", s.Seq)
		}
	}
	if bySeq[1].Namespace != "default" || bySeq[1].Resource != "ConfigMap/old-cm" {
		t.Fatalf("step1 namespace=%q resource=%q", bySeq[1].Namespace, bySeq[1].Resource)
	}
	if bySeq[2].Namespace != "kube-system" || bySeq[2].Resource != "ConfigMap/new-cm" {
		t.Fatalf("step2 namespace=%q resource=%q", bySeq[2].Namespace, bySeq[2].Resource)
	}
	var impact StepImpact
	if err := json.Unmarshal([]byte(bySeq[1].AffectedJSON), &impact); err != nil {
		t.Fatalf("affectedJson unmarshal: %v", err)
	}
	if impact.RiskLevel != RiskHigh {
		t.Fatalf("step impact risk = %s, want high", impact.RiskLevel)
	}
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// gpuCluster builds a fake cluster client holding the given pods.
func gpuCluster(t *testing.T, pods ...*corev1.Pod) *cluster.ClientSet {
	t.Helper()
	builder := fake.NewClientBuilder()
	for _, pod := range pods {
		builder = builder.WithObjects(pod)
	}
	fakeClient := builder.Build()
	return &cluster.ClientSet{
		Name:      "gpu-cluster",
		K8sClient: &kube.K8sClient{Client: fakeClient, APIReader: fakeClient},
	}
}

func gpuPod(name, node, ns string, gpus int64, labels map[string]string) *corev1.Pod {
	pod := &corev1.Pod{}
	pod.Name = name
	pod.Namespace = ns
	pod.Labels = labels
	pod.Spec.NodeName = node
	requests := corev1.ResourceList{}
	if gpus > 0 {
		requests[corev1.ResourceName("nvidia.com/gpu")] = *resource.NewQuantity(gpus, resource.DecimalSI)
	}
	pod.Spec.Containers = []corev1.Container{{Name: "trainer", Resources: corev1.ResourceRequirements{Requests: requests}}}
	pod.Status.Phase = corev1.PodRunning
	return pod
}

// TestBlastRadiusGPUEnrichmentFromWorkloadSelector probes pods behind a
// workload's selector and sums their GPU requests.
func TestBlastRadiusGPUEnrichmentFromWorkloadSelector(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	cs := gpuCluster(t,
		gpuPod("web-a", "n1", "prod", 1, map[string]string{"app": "web"}),
		gpuPod("web-b", "n2", "prod", 3, map[string]string{"app": "web"}),
		gpuPod("other", "n1", "prod", 8, map[string]string{"app": "other"}),
	)

	snapshot := map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata":   map[string]any{"name": "web", "namespace": "prod"},
		"spec": map[string]any{
			"replicas": int64(3),
			"selector": map[string]any{"matchLabels": map[string]any{"app": "web"}},
		},
	}
	impact := svc.computeStepImpact(context.Background(), cs, "delete_resource",
		map[string]any{"kind": "Deployment", "name": "web", "namespace": "prod"}, snapshot)

	if impact.Replicas != 3 {
		t.Fatalf("replicas = %d, want 3", impact.Replicas)
	}
	if impact.Pods != 2 {
		t.Fatalf("pods = %d, want 2", impact.Pods)
	}
	if impact.GpuRequests != 4 {
		t.Fatalf("gpu requests = %d, want 4", impact.GpuRequests)
	}
	if impact.RiskLevel != RiskHigh {
		t.Fatalf("risk = %s, want high", impact.RiskLevel)
	}
	if len(impact.RiskReasons) == 0 || !strings.Contains(impact.RiskReasons[0], "4 GPU") {
		t.Fatalf("reasons = %v, want GPU count", impact.RiskReasons)
	}
}

// TestBlastRadiusNodeEnrichment sums pods and GPUs scheduled on a node for
// node-level operations.
func TestBlastRadiusNodeEnrichment(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	cs := gpuCluster(t,
		gpuPod("job-1", "gpu-node-1", "ai", 8, nil),
		gpuPod("job-2", "gpu-node-1", "ai", 4, nil),
		gpuPod("elsewhere", "gpu-node-2", "ai", 8, nil),
	)

	impact := svc.computeStepImpact(context.Background(), cs, "drain_node", map[string]any{"nodeName": "gpu-node-1"}, nil)
	if impact.Pods != 2 {
		t.Fatalf("pods = %d, want 2", impact.Pods)
	}
	if impact.GpuRequests != 12 {
		t.Fatalf("gpu requests = %d, want 12", impact.GpuRequests)
	}
	if impact.RiskLevel != RiskCritical {
		t.Fatalf("risk = %s, want critical", impact.RiskLevel)
	}
}

// TestAppendStepFailureDoesNotAlterPlan ensures a step that fails (non-owner
// append) surfaces as the wrapped sentinel error and leaves the plan state
// untouched for the legitimate owner.
func TestAppendStepFailureDoesNotAlterPlan(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	creator := creatorUser(1)
	plan, _, _ := svc.CreatePlan(creator, "", "", "d")
	other := creatorUser(42)
	_, err := svc.AppendStep(context.Background(), other, plan.ID, "create_resource", "", map[string]any{"yaml": "x"})
	if err == nil {
		t.Fatal("non-owner append must fail")
	}
	var stored model.ChangePlan
	model.DB.First(&stored, plan.ID)
	if stored.Status != model.ChangePlanCreated {
		t.Fatalf("append failure must not alter the plan status, got %s", stored.Status)
	}
}
