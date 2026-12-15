package gpu

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func gpuPod(node, namespace, name string, count int, uuids string) corev1.Pod {
	container := corev1.Container{
		Name: "main",
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{
				"nvidia.com/gpu": *resource.NewQuantity(int64(count), resource.DecimalSI),
			},
		},
	}
	if uuids != "" {
		container.Env = []corev1.EnvVar{{Name: "NVIDIA_VISIBLE_DEVICES", Value: uuids}}
	}
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec: corev1.PodSpec{
			NodeName:   node,
			Containers: []corev1.Container{container},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

func TestBuildCardsPinsByUUID(t *testing.T) {
	pods := []corev1.Pod{
		gpuPod("node-a", "ml", "trainer", 1, "GPU-11111111-1111-1111-1111-111111111111"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 4, "NVIDIA-A100", pods)

	owned := 0
	for _, card := range cards {
		if card.Owner != nil {
			owned++
			if card.Attribution != AttributionUUID {
				t.Errorf("card %d attribution = %q, want %q", card.Index, card.Attribution, AttributionUUID)
			}
			if card.Owner.Pod != "trainer" {
				t.Errorf("card %d owner = %q, want trainer", card.Index, card.Owner.Pod)
			}
		}
	}
	if owned != 1 {
		t.Fatalf("owned cards = %d, want 1", owned)
	}
}

func TestBuildCardsFallsBackToInferred(t *testing.T) {
	pods := []corev1.Pod{
		gpuPod("node-a", "ml", "job-a", 2, ""),
		gpuPod("node-a", "ml", "job-b", 1, ""),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 4, "", pods)

	owned := 0
	for _, card := range cards {
		if card.Owner == nil {
			continue
		}
		owned++
		if card.Attribution != AttributionInferred {
			t.Errorf("card %d attribution = %q, want %q", card.Index, card.Attribution, AttributionInferred)
		}
	}
	if owned != 3 {
		t.Fatalf("owned cards = %d, want 3", owned)
	}
	// The three claimed slots must be distinct.
	seen := map[int]bool{}
	for _, card := range cards {
		if card.Owner == nil {
			continue
		}
		if seen[card.Index] {
			t.Errorf("card index %d claimed twice", card.Index)
		}
		seen[card.Index] = true
	}
}

func TestBuildCardsIgnoresOtherNodes(t *testing.T) {
	pods := []corev1.Pod{
		gpuPod("node-b", "ml", "elsewhere", 2, "GPU-22222222-2222-2222-2222-222222222222"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 2, "", pods)
	for _, card := range cards {
		if card.Owner != nil {
			t.Fatalf("card %d owned by a pod on another node", card.Index)
		}
	}
}

func TestContainerGPUUUIDsIgnoresIndexes(t *testing.T) {
	container := corev1.Container{
		Env: []corev1.EnvVar{{Name: "NVIDIA_VISIBLE_DEVICES", Value: "0,1"}},
	}
	if got := containerGPUUUIDs(&container); got != nil {
		t.Fatalf("containerGPUUUIDs() = %v, want nil for index list", got)
	}
}

func TestClassifyQueueReason(t *testing.T) {
	cases := []struct {
		message string
		want    QueueReason
	}{
		{"0/12 nodes are available: 12 Insufficient nvidia.com/gpu.", ReasonInsufficientGPU},
		{"0/3 nodes are available: 3 node(s) had untolerated taint {nvidia.com/gpu: unhealthy}.", ReasonTaintMismatch},
		{"0/5 nodes are available: 5 node(s) didn't match Pod's node affinity/selector.", ReasonSelectorMismatch},
		{"node(s) were unschedulable", ReasonUnschedulable},
		{"something else entirely", ReasonUnknown},
	}
	for _, tc := range cases {
		if got := classifyQueueReason(tc.message); got != tc.want {
			t.Errorf("classifyQueueReason(%q) = %q, want %q", tc.message, got, tc.want)
		}
	}
}

func TestNodeGPUResource(t *testing.T) {
	node := &corev1.Node{
		Status: corev1.NodeStatus{
			Allocatable: corev1.ResourceList{
				"nvidia.com/gpu": *resource.NewQuantity(8, resource.DecimalSI),
			},
		},
	}
	vendor, key, ok := nodeGPUResource(node)
	if !ok {
		t.Fatal("nodeGPUResource() did not find nvidia.com/gpu")
	}
	if vendor != VendorNVIDIA {
		t.Errorf("vendor = %q, want %q", vendor, VendorNVIDIA)
	}
	if key != corev1.ResourceName("nvidia.com/gpu") {
		t.Errorf("key = %q", key)
	}

	cpuOnly := &corev1.Node{Status: corev1.NodeStatus{Allocatable: corev1.ResourceList{}}}
	if _, _, ok := nodeGPUResource(cpuOnly); ok {
		t.Error("nodeGPUResource() reported GPU on a CPU-only node")
	}
}

func TestBuildNodeGPUQuarantine(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "node-a",
			Labels: map[string]string{"nvidia.com/gpu.product": "NVIDIA-H100-80GB"},
		},
		Spec: corev1.NodeSpec{
			Unschedulable: true,
			Taints: []corev1.Taint{
				{Key: "nvidia.com/gpu", Value: "unhealthy", Effect: corev1.TaintEffectNoSchedule},
			},
		},
		Status: corev1.NodeStatus{
			Capacity:    corev1.ResourceList{"nvidia.com/gpu": *resource.NewQuantity(8, resource.DecimalSI)},
			Allocatable: corev1.ResourceList{"nvidia.com/gpu": *resource.NewQuantity(8, resource.DecimalSI)},
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
				{Type: "GpuXidError", Status: corev1.ConditionTrue, Reason: "Xid79", Message: "GPU has fallen off the bus"},
			},
		},
	}

	got := buildNodeGPU(node, VendorNVIDIA, "nvidia.com/gpu", nil)
	if !got.Quarantined {
		t.Error("Quarantined = false, want true for cordoned node with NoSchedule taint")
	}
	if got.Model != "NVIDIA-H100-80GB" {
		t.Errorf("Model = %q", got.Model)
	}
	if len(got.Health) != 1 || got.Health[0].Type != "GpuXidError" {
		t.Fatalf("Health = %+v, want one GpuXidError condition", got.Health)
	}
	if got.Capacity != 8 || got.Allocatable != 8 || got.Free != 8 {
		t.Errorf("capacity/allocatable/free = %d/%d/%d, want 8/8/8", got.Capacity, got.Allocatable, got.Free)
	}
}
func TestConditionIsProblem(t *testing.T) {
	cases := []struct {
		conditionType string
		status        string
		want          bool
	}{
		{"GpuDriverReady", "True", false},
		{"GpuDriverReady", "False", true},
		{"GpuXidError", "True", true},
		{"GpuXidError", "False", false},
		{"GpuThermalWarning", "True", true},
		{"GpuHealthy", "True", false},
		{"GpuHealthy", "Unknown", true},
		{"FabricManagerAvailable", "True", false},
	}
	for _, tc := range cases {
		if got := conditionIsProblem(tc.conditionType, tc.status); got != tc.want {
			t.Errorf("conditionIsProblem(%q, %q) = %v, want %v", tc.conditionType, tc.status, got, tc.want)
		}
	}
}
