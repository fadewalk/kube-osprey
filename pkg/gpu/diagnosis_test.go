package gpu

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func findingByCode(findings []Finding, code string) []Finding {
	out := make([]Finding, 0)
	for _, f := range findings {
		if f.Code == code {
			out = append(out, f)
		}
	}
	return out
}

func hasAction(f Finding, action string) bool {
	for _, item := range f.Actions {
		if item == action {
			return true
		}
	}
	return false
}

func TestDiagnosisNodeFindings(t *testing.T) {
	nodes := []NodeGPU{
		{
			Name: "gpu-a", Ready: true, Schedulable: false, Capacity: 8, Allocatable: 8, Free: 8,
			Quarantined: true,
			Health: []HealthCondition{{
				Type: "GpuXidError", Status: "True", Reason: "Xid79", Message: "GPU has fallen off the bus", Problem: true,
			}},
			Taints:        []NodeTaint{{Key: "nvidia.com/gpu", Value: "unhealthy", Effect: "NoSchedule"}},
			DriverVersion: "550.54.15",
		},
		{Name: "gpu-b", Ready: false, Schedulable: true, Capacity: 8, Allocatable: 8, DriverVersion: "550.54.15"},
		{Name: "gpu-c", Ready: true, Schedulable: true, Capacity: 8, Allocatable: 0, DriverVersion: "535.104.05"},
		{Name: "gpu-d", Ready: true, Schedulable: true, Capacity: 4, Allocatable: 4, Free: 4, DriverVersion: "550.54.15"},
	}
	allNodes := []corev1.Node{
		{ObjectMeta: metav1.ObjectMeta{Name: "gpu-a"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gpu-b"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gpu-c"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "gpu-d"}},
		{ObjectMeta: metav1.ObjectMeta{
			Name:   "gpu-e",
			Labels: map[string]string{"nvidia.com/gpu.product": "NVIDIA-H100-80GB", "nvidia.com/gpu.present": "true"},
		}},
	}
	report := buildDiagnosis(diagnosisInput{nodes: nodes, allNodes: allNodes})

	health := findingByCode(report.Findings, "node_health_condition")
	if len(health) != 1 || health[0].Severity != SeverityCritical || health[0].Node != "gpu-a" {
		t.Fatalf("node_health_condition = %+v", health)
	}
	if got := findingByCode(report.Findings, "node_quarantined"); len(got) != 0 {
		t.Fatalf("quarantine should be folded into the health condition finding, got %+v", got)
	}
	if got := findingByCode(report.Findings, "node_not_ready"); len(got) != 1 || got[0].Node != "gpu-b" {
		t.Fatalf("node_not_ready = %+v", got)
	}
	if got := findingByCode(report.Findings, "gpu_unavailable"); len(got) != 1 || got[0].Node != "gpu-c" {
		t.Fatalf("gpu_unavailable = %+v", got)
	}
	missing := findingByCode(report.Findings, "device_plugin_missing")
	if len(missing) != 1 || missing[0].Node != "gpu-e" {
		t.Fatalf("device_plugin_missing = %+v", missing)
	}
	if got := findingByCode(report.Findings, "driver_mismatch"); len(got) != 1 || len(got[0].Evidence) != 2 {
		t.Fatalf("driver_mismatch = %+v", got)
	}
	// gpu-d is the only unaffected node; node_health_condition and driver_mismatch
	// mark their nodes as affected too, so total affected = a,b,c.
	if report.Summary.Nodes != 4 || report.Summary.NodesAffected != 3 || report.Summary.HealthyNodes != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if report.Summary.TotalGPUs != 20 || report.Summary.FreeGPUs != 12 {
		t.Fatalf("gpu summary = %+v", report.Summary)
	}
}

func TestDiagnosisQuarantineWithoutHealthCondition(t *testing.T) {
	report := buildDiagnosis(diagnosisInput{nodes: []NodeGPU{{
		Name: "gpu-a", Ready: true, Schedulable: false, Capacity: 4, Allocatable: 4, Free: 4,
		Quarantined: true,
		Taints:      []NodeTaint{{Key: "node.kubernetes.io/unschedulable", Effect: "NoSchedule"}},
	}}})
	got := findingByCode(report.Findings, "node_quarantined")
	if len(got) != 1 || got[0].Severity != SeverityWarning {
		t.Fatalf("node_quarantined = %+v", got)
	}
}

func TestDiagnosisPendingWorkloadGrouping(t *testing.T) {
	workload := &WorkloadRef{Kind: "PyTorchJob", Name: "train-resnet", Namespace: "ml", Group: "kubeflow.org"}
	queued := []QueuedPod{
		{
			Namespace: "ml", Pod: "train-resnet-worker-0", GPU: 4, Reason: ReasonInsufficientGPU,
			Message: "0/8 nodes are available: 8 Insufficient nvidia.com/gpu.", Workload: workload,
		},
		{
			Namespace: "ml", Pod: "train-resnet-worker-1", GPU: 4, Reason: ReasonInsufficientGPU,
			Message: "0/8 nodes are available: 8 Insufficient nvidia.com/gpu.", Workload: workload,
		},
	}
	report := buildDiagnosis(diagnosisInput{queued: queued})
	got := findingByCode(report.Findings, "workload_pending")
	if len(got) != 1 {
		t.Fatalf("expected one grouped finding, got %+v", got)
	}
	f := got[0]
	if f.Workload == nil || f.Workload.Name != "train-resnet" || len(f.Evidence) != 2 {
		t.Fatalf("grouped finding = %+v", f)
	}
	if !hasAction(f, "add_capacity") || !hasAction(f, "check_quota") {
		t.Fatalf("actions = %v", f.Actions)
	}
	if report.Summary.WorkloadsAffected != 1 || report.Summary.Warning != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
}

func TestDiagnosisPodFailures(t *testing.T) {
	pod := gpuPod("gpu-a", "trainer-0", 1, "")
	pod.Namespace = "ml"
	pod.Status.Phase = corev1.PodRunning
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
		Name:         "main",
		RestartCount: 7,
		State: corev1.ContainerState{
			Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off restarting failed container"},
		},
		LastTerminationState: corev1.ContainerState{
			Terminated: &corev1.ContainerStateTerminated{
				Reason: "OOMKilled", ExitCode: 137, Message: "NVIDIA Xid 13: Graphics Exception",
			},
		},
	}}
	workloads := map[string]*WorkloadRef{
		"ml/trainer-0": {Kind: "Job", Name: "trainer", Namespace: "ml"},
	}
	report := buildDiagnosis(diagnosisInput{
		nodes:     []NodeGPU{{Name: "gpu-a", Ready: true, Schedulable: true, Capacity: 1, Allocatable: 1, Free: 1}},
		pods:      []corev1.Pod{pod},
		workloads: workloads,
	})
	got := findingByCode(report.Findings, "pod_failing")
	if len(got) != 1 {
		t.Fatalf("pod_failing = %+v", got)
	}
	f := got[0]
	if f.Workload == nil || f.Workload.Kind != "Job" || len(f.Evidence) != 2 {
		t.Fatalf("finding = %+v", f)
	}
	if !hasAction(f, "check_memory_limit") || !hasAction(f, "check_gpu_health") || !hasAction(f, "inspect_pod_logs") {
		t.Fatalf("actions = %v", f.Actions)
	}
}

func TestDiagnosisHardwareEvents(t *testing.T) {
	nodes := []NodeGPU{{Name: "gpu-a", Ready: true, Schedulable: true, Capacity: 4, Allocatable: 4, Free: 4}}
	pod := gpuPod("gpu-a", "trainer-0", 1, "")
	pod.Namespace = "ml"
	events := []corev1.Event{
		{
			ObjectMeta:     metav1.ObjectMeta{Name: "evt-1", Namespace: "default"},
			InvolvedObject: corev1.ObjectReference{Kind: "Node", Name: "gpu-a"},
			Reason:         "GPUError",
			Message:        "Xid 79: GPU has fallen off the bus",
			Count:          3,
			LastTimestamp:  metav1.NewTime(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)),
		},
		{
			ObjectMeta:     metav1.ObjectMeta{Name: "evt-2", Namespace: "default"},
			InvolvedObject: corev1.ObjectReference{Kind: "Node", Name: "cpu-node"},
			Reason:         "GPUError",
			Message:        "Xid 79 on a non-GPU node should be ignored",
		},
		{
			ObjectMeta:     metav1.ObjectMeta{Name: "evt-3", Namespace: "ml"},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: "ml", Name: "trainer-0"},
			Reason:         "NVLinkError",
			Message:        "NVLink error detected",
		},
	}
	report := buildDiagnosis(diagnosisInput{
		nodes: nodes, pods: []corev1.Pod{pod}, events: events,
		workloads: map[string]*WorkloadRef{"ml/trainer-0": {Kind: "Job", Name: "trainer", Namespace: "ml"}},
	})
	got := findingByCode(report.Findings, "hardware_event")
	if len(got) != 2 {
		t.Fatalf("hardware_event = %+v", got)
	}
	var nodeFinding, podFinding *Finding
	for i := range got {
		if got[i].Node == "gpu-a" {
			nodeFinding = &got[i]
		}
		if got[i].Pod == "trainer-0" {
			podFinding = &got[i]
		}
	}
	if nodeFinding == nil || nodeFinding.Severity != SeverityCritical || nodeFinding.Evidence[0].Count != 3 {
		t.Fatalf("node event = %+v", nodeFinding)
	}
	if podFinding == nil || podFinding.Workload == nil || podFinding.Workload.Name != "trainer" {
		t.Fatalf("pod event = %+v", podFinding)
	}
}

func TestDiagnosisSchedulingFindings(t *testing.T) {
	report := buildDiagnosis(diagnosisInput{scheduling: SchedulingReport{
		Kueue: &KueueReport{
			ClusterQueues: []ClusterQueueUse{{Name: "gpu-queue", Stopped: true, Pending: 4}},
			Pending:       []QueuedWorkload{{Namespace: "ml", Name: "job-a", ClusterQueue: "gpu-queue", Reason: "Pending", Message: "quota not reserved"}},
		},
		Volcano: &VolcanoReport{PodGroups: []PodGroupStatus{
			{Namespace: "ml", Name: "gang-a", MinMember: 4, Running: 2, Phase: "Pending", Ready: false},
			{Namespace: "ml", Name: "gang-b", MinMember: 2, Running: 2, Phase: "Running", Ready: true},
		}},
	}})
	if got := findingByCode(report.Findings, "kueue_stopped"); len(got) != 1 {
		t.Fatalf("kueue_stopped = %+v", got)
	}
	if got := findingByCode(report.Findings, "kueue_pending"); len(got) != 1 || len(got[0].Evidence) != 1 {
		t.Fatalf("kueue_pending = %+v", got)
	}
	gangs := findingByCode(report.Findings, "volcano_gang_incomplete")
	if len(gangs) != 1 || len(gangs[0].Evidence) != 1 || gangs[0].Evidence[0].Ref != "ml/gang-a" {
		t.Fatalf("volcano_gang_incomplete = %+v", gangs)
	}
}

func TestDiagnosisSortsCriticalFirstAndTruncates(t *testing.T) {
	nodes := make([]NodeGPU, 0, 110)
	for i := 0; i < 110; i++ {
		nodes = append(nodes, NodeGPU{
			Name:        "node-" + string(rune('a'+i%26)) + "-" + itoa(i),
			Ready:       false,
			Capacity:    8,
			Allocatable: 8,
		})
	}
	report := buildDiagnosis(diagnosisInput{nodes: nodes})
	if len(report.Findings) != maxDiagnosisFindings {
		t.Fatalf("findings = %d, want %d", len(report.Findings), maxDiagnosisFindings)
	}
	for _, f := range report.Findings {
		if f.Severity != SeverityCritical {
			t.Fatalf("expected critical findings first, got %+v", f)
		}
	}
	if len(report.Notes) == 0 {
		t.Fatal("expected truncation note")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
