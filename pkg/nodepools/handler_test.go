package nodepools

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestValidatePoolName(t *testing.T) {
	valid := []string{"gpu", "gpu-a100", "pool1", "a"}
	for _, name := range valid {
		if err := validatePoolName(name); err != nil {
			t.Errorf("validatePoolName(%q) = %v, want nil", name, err)
		}
	}
	invalid := []string{"", "  ", "GPU", "gpu_a100", "-gpu", "gpu-", UnassignedPool}
	for _, name := range invalid {
		if err := validatePoolName(name); err == nil {
			t.Errorf("validatePoolName(%q) = nil, want error", name)
		}
	}
	long := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := validatePoolName(long); err == nil {
		t.Error("validatePoolName(64 chars) = nil, want error")
	}
}

func TestFormatCPU(t *testing.T) {
	cases := map[int64]string{
		0:     "0",
		1000:  "1",
		16000: "16",
		2500:  "2.5",
		500:   "0.5",
	}
	for millis, want := range cases {
		if got := formatCPU(millis); got != want {
			t.Errorf("formatCPU(%d) = %q, want %q", millis, got, want)
		}
	}
}

func TestFormatMemory(t *testing.T) {
	gi := int64(1024 * 1024 * 1024)
	cases := map[int64]string{
		0:           "0",
		16 * gi:     "16Gi",
		gi / 2:      "512Mi",
		1024 * 1024: "1Mi",
		2048:        "2Ki",
	}
	for bytes, want := range cases {
		if got := formatMemory(bytes); got != want {
			t.Errorf("formatMemory(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestNodeRolesFallsBackToWorker(t *testing.T) {
	plain := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n1"}}
	if roles := nodeRoles(plain); len(roles) != 1 || roles[0] != "worker" {
		t.Fatalf("nodeRoles(plain) = %v, want [worker]", roles)
	}

	control := &corev1.Node{ObjectMeta: metav1.ObjectMeta{
		Name:   "cp1",
		Labels: map[string]string{"node-role.kubernetes.io/control-plane": ""},
	}}
	if roles := nodeRoles(control); len(roles) != 1 || roles[0] != "control-plane" {
		t.Fatalf("nodeRoles(control) = %v, want [control-plane]", roles)
	}
}

func TestNodeRefReportsReadinessAndCapacity(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "n1",
			Labels: map[string]string{LabelKey: "gpu"},
		},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
			},
			Capacity: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("8"),
				corev1.ResourceMemory: resource.MustParse("32Gi"),
				corev1.ResourcePods:   resource.MustParse("110"),
			},
			Addresses: []corev1.NodeAddress{
				{Type: corev1.NodeInternalIP, Address: "10.0.0.11"},
			},
			NodeInfo: corev1.NodeSystemInfo{KubeletVersion: "v1.30.2"},
		},
	}
	ref := nodeRef(node)
	if !ref.Ready {
		t.Error("Ready = false, want true")
	}
	if !ref.Schedulable {
		t.Error("Schedulable = false, want true")
	}
	if ref.CPU != "8" || ref.Memory != "32Gi" || ref.PodCapacity != "110" {
		t.Errorf("capacity = %s/%s/%s, want 8/32Gi/110", ref.CPU, ref.Memory, ref.PodCapacity)
	}
	if ref.InternalAddr != "10.0.0.11" {
		t.Errorf("InternalAddr = %q, want 10.0.0.11", ref.InternalAddr)
	}
	if ref.KubeletVer != "v1.30.2" {
		t.Errorf("KubeletVer = %q, want v1.30.2", ref.KubeletVer)
	}
}
