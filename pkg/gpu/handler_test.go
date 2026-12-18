package gpu

import (
	"context"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func gpuPod(node, name string, count int, uuids string) corev1.Pod {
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
		ObjectMeta: metav1.ObjectMeta{Namespace: "ml", Name: name},
		Spec: corev1.PodSpec{
			NodeName:   node,
			Containers: []corev1.Container{container},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

func TestBuildCardsPinsByUUID(t *testing.T) {
	pods := []corev1.Pod{
		gpuPod("node-a", "trainer", 1, "GPU-11111111-1111-1111-1111-111111111111"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 4, "NVIDIA-A100", pods, nil)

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
		gpuPod("node-a", "job-a", 2, ""),
		gpuPod("node-a", "job-b", 1, ""),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 4, "", pods, nil)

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
		gpuPod("node-b", "elsewhere", 2, "GPU-22222222-2222-2222-2222-222222222222"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 2, "", pods, nil)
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

	got := buildNodeGPU(node, VendorNVIDIA, "nvidia.com/gpu", nil, nil)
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

// migNode builds a node that advertises only MIG slice resources, like every
// mig.strategy=single node: no nvidia.com/gpu key at all.
func migNode(name string, profiles map[string]int) *corev1.Node {
	capacity := corev1.ResourceList{}
	allocatable := corev1.ResourceList{}
	for profile, count := range profiles {
		key := corev1.ResourceName("nvidia.com/mig-" + profile)
		capacity[key] = gpuQuantity(count)
		allocatable[key] = gpuQuantity(count)
	}
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"nvidia.com/mig.strategy": "single",
				"nvidia.com/mig.config":   "all-1g.5gb",
			},
		},
		Status: corev1.NodeStatus{
			Capacity:    capacity,
			Allocatable: allocatable,
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
}

// migPod builds a Running pod requesting `count` slices of one MIG profile.
func migPod(node, name, profile string, count int) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ml", Name: name},
		Spec: corev1.PodSpec{
			NodeName: node,
			Containers: []corev1.Container{{
				Name: "main",
				Resources: corev1.ResourceRequirements{
					Limits: corev1.ResourceList{
						corev1.ResourceName("nvidia.com/mig-" + profile): gpuQuantity(count),
					},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

func TestNodeGPUResourceRecognizesMIGSingleStrategy(t *testing.T) {
	node := migNode("mig-a", map[string]int{"1g.5gb": 4})
	vendor, key, ok := nodeGPUResource(node)
	if !ok {
		t.Fatal("nodeGPUResource() skipped a mig.strategy=single node")
	}
	if vendor != VendorNVIDIA {
		t.Errorf("vendor = %q, want %q", vendor, VendorNVIDIA)
	}
	if key != corev1.ResourceName("nvidia.com/mig-1g.5gb") {
		t.Errorf("key = %q, want the first MIG profile key", key)
	}

	// A capacity-only MIG node (device plugin down) is still a GPU node.
	capacityOnly := migNode("mig-b", map[string]int{"1g.5gb": 2})
	capacityOnly.Status.Allocatable = corev1.ResourceList{}
	if _, _, ok := nodeGPUResource(capacityOnly); !ok {
		t.Error("nodeGPUResource() skipped a capacity-only MIG node")
	}

	cpuOnly := &corev1.Node{Status: corev1.NodeStatus{Allocatable: corev1.ResourceList{}}}
	if _, _, ok := nodeGPUResource(cpuOnly); ok {
		t.Error("nodeGPUResource() reported a GPU on a CPU-only node")
	}
}

func TestBuildNodeGPUsIncludesMIGSingleNodes(t *testing.T) {
	nodes := []corev1.Node{*migNode("mig-a", map[string]int{"1g.5gb": 4})}
	pods := []corev1.Pod{migPod("mig-a", "trainer-0", "1g.5gb", 2)}

	got := buildNodeGPUs(nodes, pods, nil)
	if len(got) != 1 || got[0].Name != "mig-a" {
		t.Fatalf("nodes = %+v, want the MIG node to be included", got)
	}
	n := &got[0]
	if n.Vendor != VendorNVIDIA || !n.MIGEnabled {
		t.Errorf("vendor/migEnabled = %q/%v, want nvidia/true", n.Vendor, n.MIGEnabled)
	}
	if n.Capacity != 4 || n.Allocatable != 4 {
		t.Fatalf("capacity/allocatable = %d/%d, want 4/4 MIG slices", n.Capacity, n.Allocatable)
	}
	if len(n.MIGProfiles) != 1 {
		t.Fatalf("MIGProfiles = %+v, want one entry", n.MIGProfiles)
	}
	profile := n.MIGProfiles[0]
	if profile.Profile != "1g.5gb" || profile.Capacity != 4 || profile.Allocated != 2 || profile.Available != 2 {
		t.Fatalf("MIGProfiles[0] = %+v, want 1g.5gb capacity=4 allocated=2 available=2", profile)
	}
	if len(n.Cards) != 4 {
		t.Fatalf("cards = %d, want one per schedulable slice", len(n.Cards))
	}
	owned := 0
	for _, card := range n.Cards {
		if card.MIGProfile != "1g.5gb" {
			t.Errorf("card %d migProfile = %q, want 1g.5gb", card.Index, card.MIGProfile)
		}
		if card.Vendor != VendorNVIDIA {
			t.Errorf("card %d vendor = %q", card.Index, card.Vendor)
		}
		if card.Owner != nil {
			owned++
			if card.Attribution != AttributionInferred {
				t.Errorf("card %d attribution = %q, want inferred", card.Index, card.Attribution)
			}
			if card.Owner.Pod != "trainer-0" {
				t.Errorf("card %d owner = %q, want trainer-0", card.Index, card.Owner.Pod)
			}
		}
	}
	if owned != 2 {
		t.Fatalf("owned slices = %d, want 2", owned)
	}
	if n.Allocated != 2 || n.Free != 2 {
		t.Fatalf("allocated/free = %d/%d, want 2/2", n.Allocated, n.Free)
	}
}

func TestBuildNodeGPUMIGMultiProfileOrdering(t *testing.T) {
	node := migNode("mig-a", map[string]int{"1g.5gb": 7, "3g.20gb": 2})
	pods := []corev1.Pod{migPod("mig-a", "big-0", "3g.20gb", 1)}

	got := buildNodeGPUs([]corev1.Node{*node}, pods, nil)
	n := &got[0]
	if n.Capacity != 9 || n.Allocatable != 9 {
		t.Fatalf("capacity/allocatable = %d/%d, want 9/9 slices", n.Capacity, n.Allocatable)
	}
	if len(n.MIGProfiles) != 2 {
		t.Fatalf("MIGProfiles = %+v, want two profiles", n.MIGProfiles)
	}
	if n.MIGProfiles[0].Profile != "1g.5gb" || n.MIGProfiles[1].Profile != "3g.20gb" {
		t.Fatalf("MIGProfiles order = %q then %q, want sorted 1g.5gb, 3g.20gb",
			n.MIGProfiles[0].Profile, n.MIGProfiles[1].Profile)
	}
	if n.MIGProfiles[1].Allocated != 1 || n.MIGProfiles[1].Available != 1 {
		t.Fatalf("3g.20gb summary = %+v, want allocated=1 available=1", n.MIGProfiles[1])
	}
	if len(n.Cards) != 9 {
		t.Fatalf("cards = %d, want 9 slices", len(n.Cards))
	}
	for i, card := range n.Cards {
		want := "1g.5gb"
		if i >= 7 {
			want = "3g.20gb"
		}
		if card.MIGProfile != want {
			t.Fatalf("card %d migProfile = %q, want %q", i, card.MIGProfile, want)
		}
		if card.Index != i {
			t.Fatalf("card %d has index %d, want a unique continuation", i, card.Index)
		}
	}
	if n.Cards[7].Owner == nil || n.Cards[7].Owner.Pod != "big-0" {
		t.Fatalf("card 7 owner = %+v, want big-0 on the first 3g.20gb slice", n.Cards[7].Owner)
	}
	if n.Cards[8].Owner != nil {
		t.Fatalf("card 8 owner = %+v, want idle", n.Cards[8].Owner)
	}
}

func TestBuildNodeGPUPlainGPUPlusMIGProfiles(t *testing.T) {
	// A mixed-strategy node: whole GPUs and MIG slices are distinct devices,
	// so capacity, cards and the MIG breakdown all cover both pools.
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "mixed-a"},
		Status: corev1.NodeStatus{
			Capacity: corev1.ResourceList{
				"nvidia.com/gpu":        gpuQuantity(2),
				"nvidia.com/mig-1g.5gb": gpuQuantity(4),
			},
			Allocatable: corev1.ResourceList{
				"nvidia.com/gpu":        gpuQuantity(2),
				"nvidia.com/mig-1g.5gb": gpuQuantity(4),
			},
			Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
	got := buildNodeGPU(node, VendorNVIDIA, "nvidia.com/gpu", nil, nil)
	if got.Capacity != 6 || got.Allocatable != 6 {
		t.Fatalf("capacity/allocatable = %d/%d, want 2 whole GPUs + 4 slices = 6/6", got.Capacity, got.Allocatable)
	}
	if len(got.MIGProfiles) != 1 || got.MIGProfiles[0].Profile != "1g.5gb" {
		t.Fatalf("MIGProfiles = %+v, want the 1g.5gb breakdown", got.MIGProfiles)
	}
	if len(got.Cards) != 6 {
		t.Fatalf("cards = %d, want 2 whole-GPU cards plus 4 slice cards", len(got.Cards))
	}
	for i, card := range got.Cards {
		if i < 2 && card.MIGProfile != "" {
			t.Errorf("card %d migProfile = %q, want a whole-GPU card", i, card.MIGProfile)
		}
		if i >= 2 && card.MIGProfile != "1g.5gb" {
			t.Errorf("card %d migProfile = %q, want 1g.5gb", i, card.MIGProfile)
		}
	}
}

func TestBuildCardsSameUUIDSharedByTwoPods(t *testing.T) {
	pods := []corev1.Pod{
		gpuPod("node-a", "tenant-a", 1, "GPU-SHARED00-0000-0000-0000-000000000001"),
		gpuPod("node-a", "tenant-b", 1, "GPU-SHARED00-0000-0000-0000-000000000001"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 4, "", pods, nil)

	sharedCount := 0
	for _, card := range cards {
		if card.Owner == nil {
			continue
		}
		sharedCount++
		if !card.Shared {
			t.Errorf("card %d shared = false, want true", card.Index)
		}
		if len(card.Owners) != 2 {
			t.Fatalf("card %d owners = %+v, want both tenants", card.Index, card.Owners)
		}
		if card.Owner.Pod != "tenant-a" {
			t.Errorf("card %d primary owner = %q, want the first tenant for compatibility", card.Index, card.Owner.Pod)
		}
		if card.Owner.VGPU != true {
			t.Errorf("card %d primary owner vGPU = false, want true on a shared card", card.Index)
		}
		for _, owner := range card.Owners {
			if !owner.VGPU {
				t.Errorf("card %d owner %q vGPU = false, want true", card.Index, owner.Pod)
			}
		}
		if card.Attribution != AttributionUUID {
			t.Errorf("card %d attribution = %q, want %q", card.Index, card.Attribution, AttributionUUID)
		}
	}
	if sharedCount != 1 {
		t.Fatalf("owned cards = %d, want exactly one shared card", sharedCount)
	}
}

func TestBuildCardsDistinctUUIDsNeverFalseShare(t *testing.T) {
	const total = 4
	// Engineer two distinct UUIDs whose hash slot collides, proving that
	// linear probing — not luck — keeps them apart.
	uuids := make([]string, 0, 2)
	for i := 0; len(uuids) < 2 && i < 1000; i++ {
		candidate := fmt.Sprintf("GPU-COLLIDE%03d-0000-0000-0000-000000000000", i)
		if uuidHash(candidate)%total == 0 {
			uuids = append(uuids, candidate)
		}
	}
	if len(uuids) < 2 {
		t.Fatalf("could not engineer a hash collision for total=%d", total)
	}

	pods := []corev1.Pod{
		gpuPod("node-a", "pod-one", 1, uuids[0]),
		gpuPod("node-a", "pod-two", 1, uuids[1]),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", total, "", pods, nil)

	owned := 0
	for _, card := range cards {
		if card.Owner == nil {
			continue
		}
		owned++
		if card.Shared || len(card.Owners) != 1 {
			t.Fatalf("card %d falsely shared: %+v", card.Index, card.Owners)
		}
	}
	if owned != 2 {
		t.Fatalf("owned cards = %d, want 2 (distinct UUIDs must not share)", owned)
	}
	if cards[0].UUID == cards[1].UUID && cards[0].UUID != "" && cards[1].UUID != "" && cards[0].Owner != nil && cards[1].Owner != nil {
		t.Fatal("two cards ended up with the same UUID")
	}
}

func TestBuildCardsFullNodeDropsExtraUUID(t *testing.T) {
	// One slot, two distinct UUIDs: the second cannot be placed and must be
	// dropped instead of evicting the first or double-booking the card.
	pods := []corev1.Pod{
		gpuPod("node-a", "first", 1, "GPU-FIRST000-0000-0000-0000-000000000001"),
		gpuPod("node-a", "second", 1, "GPU-SECOND000-0000-0000-0000-000000000002"),
	}
	cards := buildCards("node-a", "nvidia.com/gpu", 1, "", pods, nil)
	if cards[0].Owner == nil || cards[0].Owner.Pod != "first" {
		t.Fatalf("card 0 owner = %+v, want the first pod to keep its slot", cards[0].Owner)
	}
	if len(cards[0].Owners) != 1 || cards[0].Shared {
		t.Fatalf("card 0 owners = %+v, want a single occupant", cards[0].Owners)
	}
}

func TestBuildCardsAttachOwnerDedupesSameContainer(t *testing.T) {
	card := Card{Index: 0}
	owner := CardOwner{Namespace: "ml", Pod: "trainer-0", Container: "main"}
	attachOwner(&card, owner, AttributionUUID)
	attachOwner(&card, owner, AttributionUUID)
	if len(card.Owners) != 1 {
		t.Fatalf("owners = %+v, want the duplicate attach to be deduped", card.Owners)
	}
	if card.Owner == nil || card.Owner.Pod != "trainer-0" {
		t.Fatalf("owner = %+v, want the primary set from the first attach", card.Owner)
	}
	if card.Shared {
		t.Error("shared = true for a single occupant, want false")
	}
}

func TestCollectQueueCountsMIGSlices(t *testing.T) {
	pending := migPod("", "mig-job-0", "1g.5gb", 2)
	pending.Status.Phase = corev1.PodPending
	pending.Status.Conditions = []corev1.PodCondition{{
		Type:    corev1.PodScheduled,
		Status:  corev1.ConditionFalse,
		Message: "0/1 nodes are available: 1 Insufficient nvidia.com/mig-1g.5gb.",
	}}
	queued := collectQueue(context.Background(), nil, []corev1.Pod{pending}, nil)
	if len(queued) != 1 {
		t.Fatalf("queued = %+v, want the MIG pod to count as a GPU workload", queued)
	}
	if queued[0].GPU != 2 {
		t.Fatalf("queued GPU = %d, want 2 MIG slices", queued[0].GPU)
	}
	if queued[0].Reason != ReasonInsufficientGPU {
		t.Fatalf("queued reason = %q, want %q", queued[0].Reason, ReasonInsufficientGPU)
	}
}

func TestPodGPURequestIncludesMIGSlices(t *testing.T) {
	pod := migPod("mig-a", "mixed-0", "2g.10gb", 3)
	pod.Spec.InitContainers = []corev1.Container{{
		Name: "init",
		Resources: corev1.ResourceRequirements{
			Limits: corev1.ResourceList{"nvidia.com/mig-1g.5gb": gpuQuantity(1)},
		},
	}}
	if got := podGPURequest(&pod); got != 4 {
		t.Fatalf("podGPURequest() = %d, want 3 slices + 1 init slice", got)
	}
	if got := filterGPUPods([]corev1.Pod{pod, {}}); len(got) != 1 {
		t.Fatalf("filterGPUPods() matched %d pods, want only the MIG pod", len(got))
	}
}
