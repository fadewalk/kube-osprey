package gpu

import (
	"testing"
)

func TestParseQueueBlockersSplitsPredicates(t *testing.T) {
	message := "0/12 nodes are available: 8 Insufficient nvidia.com/gpu, 2 Insufficient cpu, 1 Insufficient memory, " +
		"1 node(s) had untolerated taint {nvidia.com/gpu: unhealthy}, 1 node(s) didn't match Pod's node affinity/selector, " +
		"1 node(s) were unschedulable, 1 node(s) didn't satisfy existing pods anti-affinity rules, " +
		"1 node(s) had volume node affinity conflict. preemption: 0/12 nodes are available: 12 Preemption is not helpful for scheduling."

	blockers := parseQueueBlockers(message)
	if len(blockers) != 8 {
		t.Fatalf("blockers = %d, want 8: %#v", len(blockers), blockers)
	}
	want := []struct {
		reason   QueueReason
		resource string
		count    int
	}{
		{ReasonInsufficientGPU, "nvidia.com/gpu", 8},
		{ReasonInsufficientCPU, "cpu", 2},
		{ReasonInsufficientMemory, "memory", 1},
		{ReasonTaintMismatch, "", 1},
		{ReasonSelectorMismatch, "", 1},
		{ReasonUnschedulable, "", 1},
		{ReasonPodAffinity, "", 1},
		{ReasonVolumeAffinity, "", 1},
	}
	for i, tc := range want {
		got := blockers[i]
		if got.Reason != tc.reason || got.Resource != tc.resource || got.Count != tc.count {
			t.Errorf("blocker[%d] = %+v, want reason=%s resource=%s count=%d", i, got, tc.reason, tc.resource, tc.count)
		}
		if got.Detail == "" {
			t.Errorf("blocker[%d] lost its raw detail", i)
		}
	}
	if got := classifyQueueReason(message); got != ReasonInsufficientGPU {
		t.Errorf("classifyQueueReason() = %s, want %s", got, ReasonInsufficientGPU)
	}
}

func TestParseQueueBlockersQuotaAndUnknown(t *testing.T) {
	quota := `pods "train-0" is forbidden: exceeded quota: gpu-quota, requested: nvidia.com/gpu=1, used: nvidia.com/gpu=8, limited: nvidia.com/gpu=8`
	blockers := parseQueueBlockers(quota)
	if len(blockers) != 1 || blockers[0].Reason != ReasonQuotaExceeded {
		t.Fatalf("quota blockers = %#v", blockers)
	}
	if got := classifyQueueReason(quota); got != ReasonQuotaExceeded {
		t.Errorf("quota classify = %s, want %s", got, ReasonQuotaExceeded)
	}

	unknown := parseQueueBlockers("something else entirely")
	if len(unknown) != 1 || unknown[0].Reason != ReasonUnknown || unknown[0].Detail != "something else entirely" {
		t.Fatalf("unknown blockers = %#v", unknown)
	}
	if got := classifyQueueReason("something else entirely"); got != ReasonUnknown {
		t.Errorf("unknown classify = %s, want %s", got, ReasonUnknown)
	}
	if blockers := parseQueueBlockers("   "); blockers != nil {
		t.Fatalf("empty message blockers = %#v, want nil", blockers)
	}
}

func TestParseQueueBlockersTaintWithCommaInsideBraces(t *testing.T) {
	message := "0/4 nodes are available: 2 node(s) had untolerated taint {dedicated: gpu,team}, 2 Insufficient nvidia.com/gpu."
	blockers := parseQueueBlockers(message)
	if len(blockers) != 2 {
		t.Fatalf("blockers = %#v, want 2", blockers)
	}
	if blockers[0].Reason != ReasonTaintMismatch || blockers[0].Count != 2 {
		t.Errorf("taint blocker = %+v", blockers[0])
	}
	if blockers[1].Reason != ReasonInsufficientGPU || blockers[1].Count != 2 {
		t.Errorf("gpu blocker = %+v", blockers[1])
	}
}

func TestBuildQueueReportGroupsByWorkload(t *testing.T) {
	trainWorkload := &WorkloadRef{Kind: "PyTorchJob", Name: "train", Namespace: "ml"}
	pods := []QueuedPod{
		{
			Namespace: "ml", Pod: "train-0", GPU: 4, Reason: ReasonInsufficientGPU,
			Since: "2026-12-17T10:00:00Z", Age: "2h",
			Message:  "0/10 nodes are available: 8 Insufficient nvidia.com/gpu, 2 node(s) had untolerated taint {gpu: unhealthy}.",
			Blockers: parseQueueBlockers("0/10 nodes are available: 8 Insufficient nvidia.com/gpu, 2 node(s) had untolerated taint {gpu: unhealthy}."),
			Workload: trainWorkload,
		},
		{
			Namespace: "ml", Pod: "train-1", GPU: 4, Reason: ReasonInsufficientGPU,
			Since: "2026-12-17T10:05:00Z", Age: "1h55m",
			Message:  "0/10 nodes are available: 8 Insufficient nvidia.com/gpu.",
			Blockers: parseQueueBlockers("0/10 nodes are available: 8 Insufficient nvidia.com/gpu."),
			Workload: trainWorkload,
		},
		{
			Namespace: "ml", Pod: "debug", GPU: 1, Reason: ReasonInsufficientCPU,
			Since: "2026-12-17T09:00:00Z", Age: "3h",
			Message:  "0/4 nodes are available: 4 Insufficient cpu.",
			Blockers: parseQueueBlockers("0/4 nodes are available: 4 Insufficient cpu."),
		},
	}

	report := buildQueueReport(pods)
	if report.Summary.PendingPods != 3 || report.Summary.PendingWorkloads != 2 || report.Summary.RequestedGPUs != 9 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if len(report.Workloads) != 2 {
		t.Fatalf("workloads = %#v", report.Workloads)
	}
	// Oldest group first: standalone debug pod started earlier.
	if report.Workloads[0].Pod != "debug" || report.Workloads[1].Workload == nil || report.Workloads[1].Workload.Name != "train" {
		t.Fatalf("workload order = %+v", report.Workloads)
	}
	train := report.Workloads[1]
	if train.Key != "workload:ml/PyTorchJob/train" || train.PodCount != 2 || train.GPUs != 8 {
		t.Errorf("train group = %+v", train)
	}
	if train.Age != "2h" || train.Since != "2026-12-17T10:00:00Z" {
		t.Errorf("train age/since = %q %q", train.Age, train.Since)
	}
	if len(train.Blockers) != 2 {
		t.Fatalf("train blockers = %#v", train.Blockers)
	}
	gpuBlocker := train.Blockers[0]
	if gpuBlocker.Reason != ReasonInsufficientGPU || gpuBlocker.Pods != 2 || gpuBlocker.Count != 8 {
		t.Errorf("gpu blocker = %+v", gpuBlocker)
	}
	taintBlocker := train.Blockers[1]
	if taintBlocker.Reason != ReasonTaintMismatch || taintBlocker.Pods != 1 || taintBlocker.Count != 2 {
		t.Errorf("taint blocker = %+v", taintBlocker)
	}
	for _, pod := range report.Pods {
		if pod.GroupKey == "" {
			t.Errorf("pod %s missing groupKey", pod.Pod)
		}
	}
	if report.Summary.ReasonCounts[string(ReasonInsufficientGPU)] != 2 || report.Summary.ReasonCounts[string(ReasonInsufficientCPU)] != 1 {
		t.Errorf("reason counts = %#v", report.Summary.ReasonCounts)
	}
}

func TestBuildQueueReportEmptyIsJSONFriendly(t *testing.T) {
	report := buildQueueReport(nil)
	if report.Pods == nil || report.Workloads == nil {
		t.Fatalf("empty report slices must be non-nil: %#v", report)
	}
	if len(report.Pods) != 0 || len(report.Workloads) != 0 || report.Summary.PendingPods != 0 {
		t.Fatalf("empty report = %#v", report)
	}
}
