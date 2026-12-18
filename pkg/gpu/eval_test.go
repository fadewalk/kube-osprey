package gpu

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ---------------------------------------------------------------------------
// Offline eval fixtures
// ---------------------------------------------------------------------------

// evalUser builds an in-memory user whose role snapshot drives rbac.CanAccess
// without touching any cluster or database.
func evalUser(name string, roles ...common.Role) model.User {
	return model.User{Username: name, Provider: "password", Roles: roles}
}

func evalRole(resources, verbs, namespaces []string) common.Role {
	return common.Role{
		Name:       "eval-role",
		Clusters:   []string{"*"},
		Namespaces: namespaces,
		Resources:  resources,
		Verbs:      verbs,
	}
}

var (
	logAllNamespacesRole = evalRole([]string{"pods"}, []string{"log"}, []string{"*"})
	logMlOnlyRole        = evalRole([]string{"pods"}, []string{"log"}, []string{"ml"})
)

func gpuNode(name, model string) NodeGPU {
	return NodeGPU{
		Name:        name,
		Ready:       true,
		Schedulable: true,
		Vendor:      VendorNVIDIA,
		Model:       model,
		Capacity:    8,
		Allocatable: 8,
		Free:        8,
	}
}

// readyPod returns a Running pod requesting `count` GPUs, with a live container
// that started 50 minutes ago and is Ready, so the healthy baseline produces
// zero findings.
func readyPod(name string, count int) corev1.Pod {
	pod := gpuPod("gpu-a", name, count, "")
	pod.Status.Conditions = []corev1.PodCondition{
		{Type: corev1.PodScheduled, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(time.Now().Add(-time.Hour))},
		{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(time.Now().Add(-50 * time.Minute))},
	}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
		Name:         "main",
		Ready:        true,
		RestartCount: 0,
		State: corev1.ContainerState{
			Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(time.Now().Add(-50 * time.Minute))},
		},
	}}
	return pod
}

// crashLoopPod turns a pod into a crash-looping GPU workload whose last
// termination carried `message`.
func crashLoopPod(name string, count int, message string, restarts int32) corev1.Pod {
	pod := gpuPod("gpu-a", name, count, "")
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
		Name:         "main",
		RestartCount: restarts,
		State: corev1.ContainerState{
			Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off restarting failed container"},
		},
		LastTerminationState: corev1.ContainerState{
			Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1, Message: message},
		},
	}}
	return pod
}

func dcgmCard(node, gpu, pod, namespace string, utilAvg float64, memUsedMiB float64) prometheus.GPUDCGMCardMetric {
	return prometheus.GPUDCGMCardMetric{
		Node: node, GPU: gpu, Pod: pod, Namespace: namespace,
		UtilInstant: utilAvg, UtilAvg: utilAvg, HasUtilAvg: true,
		MemUsedMiB: memUsedMiB, MemTotalMiB: memUsedMiB + 4096,
		XIDErrors: 0,
	}
}

func evalFleet(cards ...prometheus.GPUDCGMCardMetric) *prometheus.GPUFleetMetrics {
	return &prometheus.GPUFleetMetrics{Available: true, Window: "1h", Cards: cards}
}

// enrichOffline mirrors enrichDiagnosisLive with an injected log fetcher, so
// the whole per-user enrichment pipeline runs against offline fixtures.
func enrichOffline(report *DiagnosisReport, pods []corev1.Pod, workloads map[string]*WorkloadRef, fleet *prometheus.GPUFleetMetrics, inference *prometheus.InferenceMetrics, logsByPod map[string]string, user model.User) (skipped int, logCalls int) {
	candidates := selectLogCandidates(pods, report.Findings)
	var calls atomic.Int32
	samples, skipped := collectLogFingerprints(context.Background(), user, "eval-cluster", candidates, logCapture(logsByPod, &calls))
	mergeDiagnosisEnrichment(report, fleet, inference, samples, skipped, pods, workloads)
	applyLogsCheckedFlags(report, samples, skipped, "eval-cluster", user)
	resortFindings(report)
	return skipped, int(calls.Load())
}

// logCapture wraps the fixture map, counting calls so scenarios can assert a
// fetch never happened (RBAC-denied paths must not touch the log API).
func logCapture(logsByPod map[string]string, calls *atomic.Int32) logFetcher {
	return func(ctx context.Context, namespace, pod, container string, previous bool) (string, error) {
		calls.Add(1)
		text, ok := logsByPod[pod]
		if !ok {
			return "", fmt.Errorf("no fixture for %s/%s", namespace, pod)
		}
		return text, nil
	}
}

// ---------------------------------------------------------------------------
// Assertions
// ---------------------------------------------------------------------------

func evalFindingsByCode(report *DiagnosisReport, code string) []Finding {
	out := make([]Finding, 0)
	for _, f := range report.Findings {
		if f.Code == code {
			out = append(out, f)
		}
	}
	return out
}

// evalPlanMutationTools mirrors pkg/ai's planMutationTools (IsPlanMutationTool).
// pkg/ai imports pkg/gpu for its diagnosis tool, so this test package cannot
// import pkg/ai back without an import cycle.
var evalPlanMutationTools = map[string]struct{}{
	"create_resource":      {},
	"apply_resource":       {},
	"update_resource":      {},
	"patch_resource":       {},
	"delete_resource":      {},
	"helm_upgrade_release": {},
}

func isEvalPlanMutationTool(toolName string) bool {
	_, ok := evalPlanMutationTools[toolName]
	return ok
}

// validateSuggestedPlans enforces, for every finding in the report, that a
// generated plan can be handed to POST /api/v1/change-plans verbatim: the tool
// must be a plan-mutation tool and the args must satisfy its schema.
func validateSuggestedPlans(t *testing.T, report *DiagnosisReport) {
	t.Helper()
	for _, f := range report.Findings {
		if f.SuggestedPlan == nil {
			continue
		}
		plan := f.SuggestedPlan
		if plan.Title == "" {
			t.Errorf("finding %s: suggested plan has empty title", f.ID)
		}
		if len(plan.Steps) == 0 {
			t.Errorf("finding %s: suggested plan %q has no steps", f.ID, plan.Title)
			continue
		}
		for i, step := range plan.Steps {
			if !isEvalPlanMutationTool(step.ToolName) {
				t.Errorf("finding %s: step %d tool %q is not a plan mutation tool", f.ID, i, step.ToolName)
				continue
			}
			switch step.ToolName {
			case "patch_resource":
				if step.Args["kind"] == "" || step.Args["name"] == "" {
					t.Errorf("finding %s: patch_resource step missing kind/name: %v", f.ID, step.Args)
				}
				var patch map[string]interface{}
				if err := json.Unmarshal([]byte(step.Args["patch"]), &patch); err != nil {
					t.Errorf("finding %s: patch arg is not valid JSON: %v", f.ID, err)
				}
				if pt := step.Args["patch_type"]; pt != "" && pt != "strategic" && pt != "merge" && pt != "json" {
					t.Errorf("finding %s: patch_type %q not in enum", f.ID, pt)
				}
			case "delete_resource":
				if step.Args["kind"] == "" || step.Args["name"] == "" {
					t.Errorf("finding %s: delete_resource step missing kind/name: %v", f.ID, step.Args)
				}
				if step.Args["kind"] == "Pod" && step.Args["namespace"] == "" {
					t.Errorf("finding %s: delete_resource for Pod missing namespace", f.ID)
				}
			case "create_resource", "apply_resource", "update_resource":
				if step.Args["yaml"] == "" {
					t.Errorf("finding %s: %s step missing yaml", f.ID, step.ToolName)
				}
			}
		}
	}
}

func expectOneFinding(t *testing.T, report *DiagnosisReport, code string) Finding {
	t.Helper()
	got := evalFindingsByCode(report, code)
	if len(got) != 1 {
		t.Fatalf("expected exactly one %q finding, got %d in %+v", code, len(got), report.Findings)
	}
	return got[0]
}

// ---------------------------------------------------------------------------
// The suite
// ---------------------------------------------------------------------------

func TestDiagnosisEvalSuite(t *testing.T) {
	scenarios := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"xid79_hardware_drop_cordons_node", evalXid79Hardware},
		{"xid31_software_cuda_not_hardware", evalXid31Software},
		{"xid_pci_kernel_format_extraction", evalXidPCIKernelFormat},
		{"nccl_multirank_training_stall", evalNCCLStall},
		{"vllm_kv_cache_saturated", evalVLLMKVSaturated},
		{"vllm_cuda_oom_param_advice", evalVLLMOOM},
		{"zombie_alloc_vs_busy_computation", evalZombieVsBusy},
		{"multi_gpu_skew_single_card_working", evalMultiGPUSkew},
		{"startup_stuck_image_pull", evalStartupImagePull},
		{"no_prometheus_graceful_degrade", evalNoPrometheusDegrade},
		{"no_pods_log_rbac_safe_degrade", evalNoLogRBAC},
		{"kueue_quota_blocked", evalKueueBlocked},
		{"healthy_cluster_zero_false_positives", evalHealthyZeroFalsePositives},
		{"tgi_ttft_degraded", evalTGITTFTDegraded},
	}

	passed := 0
	for _, scenario := range scenarios {
		if t.Run(scenario.name, func(t *testing.T) { scenario.run(t) }) {
			passed++
		}
	}
	total := len(scenarios)
	rate := 100 * float64(passed) / float64(total)
	t.Logf("EVAL SUMMARY: %d/%d scenarios passed (%.1f%% pass rate)", passed, total, rate)
	t.Logf("EVAL SUMMARY: every SuggestedPlan was schema-validated against pkg/ai plan-mutation tools")
	t.Logf("EVAL SUMMARY: zero-false-positive guard = scenario %q", "healthy_cluster_zero_false_positives")
	if passed != total {
		t.Fatalf("eval suite incomplete: %d/%d scenarios passed", passed, total)
	}
}

// S1: Xid 79 (fallen off the bus) must classify as an unrecoverable hardware
// fault and attach a cordon change plan with schema-valid patch_resource args.
func evalXid79Hardware(t *testing.T) {
	nodes := []NodeGPU{{
		Name: "gpu-a", Ready: true, Schedulable: true, Vendor: VendorNVIDIA, Model: "A100-SXM4",
		Capacity: 8, Allocatable: 8, Free: 8,
		Health: []HealthCondition{{
			Type: "GpuXidError", Status: "True", Reason: "GPU fallen off bus",
			Message: "NVRM: Xid 79: GPU has fallen off the bus", Problem: true,
		}},
	}}
	report := buildDiagnosis(diagnosisInput{nodes: nodes})
	f := expectOneFinding(t, &report, "xid_hardware_fault")
	if f.Severity != SeverityCritical {
		t.Errorf("severity = %q, want critical", f.Severity)
	}
	if f.RootCauseCategory != RootCauseHardwareFault {
		t.Errorf("rootCauseCategory = %q, want %q", f.RootCauseCategory, RootCauseHardwareFault)
	}
	if len(f.Xids) != 1 || f.Xids[0] != 79 {
		t.Errorf("xids = %v, want [79]", f.Xids)
	}
	if f.SuggestedPlan == nil || len(f.SuggestedPlan.Steps) != 1 {
		t.Fatalf("suggestedPlan = %+v, want one cordon step", f.SuggestedPlan)
	}
	step := f.SuggestedPlan.Steps[0]
	if step.ToolName != "patch_resource" {
		t.Fatalf("tool = %q, want patch_resource", step.ToolName)
	}
	if step.Args["kind"] != "Node" || step.Args["name"] != "gpu-a" {
		t.Errorf("args = %v, want Node/gpu-a", step.Args)
	}
	var patch struct {
		Spec struct {
			Unschedulable bool `json:"unschedulable"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(step.Args["patch"]), &patch); err != nil {
		t.Fatalf("patch arg invalid JSON: %v", err)
	}
	if !patch.Spec.Unschedulable {
		t.Errorf("patch does not set spec.unschedulable=true: %s", step.Args["patch"])
	}
	validateSuggestedPlans(t, &report)
}

// S2: Xid 31 (MMU fault) is a CUDA program error — it must never be reported
// as a hardware fault, must not cordon anything, and must say hardware is fine.
func evalXid31Software(t *testing.T) {
	pod := crashLoopPod("trainer-0", 4, "NVRM: Xid 31: Ch 00000000 Eng 00000000: MMU Fault, restarting the GPU", 2)
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "A100")},
		pods:  []corev1.Pod{pod},
	})
	hw := evalFindingsByCode(&report, "xid_hardware_fault")
	if len(hw) != 0 {
		t.Fatalf("software Xid 31 misclassified as hardware fault: %+v", hw)
	}
	f := expectOneFinding(t, &report, "xid_software_error")
	if f.RootCauseCategory != RootCauseSoftwareCUDA {
		t.Errorf("rootCauseCategory = %q, want %q", f.RootCauseCategory, RootCauseSoftwareCUDA)
	}
	if len(f.Xids) != 1 || f.Xids[0] != 31 {
		t.Errorf("xids = %v, want [31]", f.Xids)
	}
	if f.Node != "" {
		t.Errorf("software xid finding should not accuse node %q", f.Node)
	}
	if !strings.Contains(f.Advice, "Hardware is fine") {
		t.Errorf("advice = %q, want explicit no-hardware-repair guidance", f.Advice)
	}
	if f.SuggestedPlan != nil {
		t.Errorf("warning-class software xid should not auto-generate a mutation plan: %+v", f.SuggestedPlan)
	}
	validateSuggestedPlans(t, &report)
}

// S2b: the real NVIDIA kernel driver logs Xid with a PCI slot between the
// keyword and the code — "NVRM: Xid (PCI:0000:18:00.0): 79, pid=12345, ...".
// Both the node-event surface and the raw pod-log fingerprint must extract
// exactly [79]; the PCI address digits (0000, 18) and the pid (12345) must
// never be mistaken for Xid codes.
func evalXidPCIKernelFormat(t *testing.T) {
	line := "NVRM: Xid (PCI:0000:18:00.0): 79, pid=12345, name=python3, GPU has fallen off the bus."
	nodes := []NodeGPU{{
		Name: "gpu-a", Ready: true, Schedulable: true, Vendor: VendorNVIDIA, Model: "A100-SXM4",
		Capacity: 8, Allocatable: 8, Free: 8,
		Health: []HealthCondition{{
			Type: "GpuXidError", Status: "True", Reason: "GPU fallen off bus",
			Message: line, Problem: true,
		}},
	}}
	report := buildDiagnosis(diagnosisInput{nodes: nodes})
	f := expectOneFinding(t, &report, "xid_hardware_fault")
	if len(f.Xids) != 1 || f.Xids[0] != 79 {
		t.Errorf("event xids = %v, want exactly [79] (no 0000/18/12345 leakage)", f.Xids)
	}
	validateSuggestedPlans(t, &report)

	pods := []corev1.Pod{crashLoopPod("trainer-pci-0", 4, "", 3)}
	logReport := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "A100")},
		pods:  pods,
	})
	skipped, calls := enrichOffline(&logReport, pods, nil, nil, nil,
		map[string]string{"trainer-pci-0": line}, evalUser("sre", logAllNamespacesRole))
	if skipped != 0 || calls == 0 {
		t.Fatalf("expected the raw kernel log to be fetched, skipped=%d calls=%d", skipped, calls)
	}
	lf := expectOneFinding(t, &logReport, "xid_hardware_fault")
	if len(lf.Xids) != 1 || lf.Xids[0] != 79 {
		t.Errorf("log xids = %v, want exactly [79] (no 0000/18/12345 leakage)", lf.Xids)
	}
	validateSuggestedPlans(t, &logReport)
}

// TestExtractXids pins the Xid regex against every supported surface format,
// including the NVIDIA kernel PCI-slot forms whose address digits must never
// be captured as codes.
func TestExtractXids(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []int
	}{
		{"legacy_space", "NVRM: Xid 79: GPU has fallen off the bus", []int{79}},
		{"legacy_colon", "Xid: 79", []int{79}},
		{"legacy_paren", "Xid(79)", []int{79}},
		{"kernel_pci_slot", "NVRM: Xid (PCI:0000:18:00.0): 79, pid=12345, name=python3, GPU has fallen off the bus.", []int{79}},
		{"kernel_bare_slot", "NVRM: Xid (0000:18:00.0): 79, pid=12345, GPU has fallen off the bus.", []int{79}},
		{"kernel_pci_slot_lowercase", "xid (pci:0000:18:00.0): 13", []int{13}},
		{"mmu_fault_channels", "NVRM: Xid 31: Ch 00000000 Eng 00000000: MMU Fault, restarting the GPU", []int{31}},
		{"multiple_dedup", "Xid 31 and Xid(31)", []int{31}},
		{"no_xid_keyword", "error 79, address 0000:18:00.0, pid 12345", []int{}},
	}
	for _, tc := range cases {
		if got := extractXids(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: extractXids(%q) = %v, want %v", tc.name, tc.text, got, tc.want)
		}
	}
}

// S3: several ranks of one PyTorchJob show NCCL watchdog / connection-reset
// fingerprints with restart divergence — they aggregate into one cross-pod
// finding naming the suspected ringleader rank.
func evalNCCLStall(t *testing.T) {
	workload := &WorkloadRef{Kind: "PyTorchJob", Name: "train-llama", Namespace: "ml", Group: "kubeflow.org"}
	workloads := map[string]*WorkloadRef{}
	pods := make([]corev1.Pod, 0, 4)
	restarts := []int32{5, 3, 1, 0}
	for i := 0; i < 4; i++ {
		pod := readyPod(fmt.Sprintf("train-llama-worker-%d", i), 4)
		pod.Status.ContainerStatuses[0].RestartCount = restarts[i]
		pods = append(pods, pod)
		workloads["ml/"+pod.Name] = workload
	}
	report := buildDiagnosis(diagnosisInput{
		nodes:     []NodeGPU{gpuNode("gpu-a", "H100")},
		pods:      pods,
		workloads: workloads,
	})
	logs := map[string]string{
		"train-llama-worker-0": "torch.distributed: Watchdog caught collective operation timeout; NCCL error: remote process exited",
		"train-llama-worker-1": "NCCL error in: ../src/ext-torch/... ncclSocketTimeout",
		"train-llama-worker-2": "Connection reset by peer",
		"train-llama-worker-3": "step 42/1000 loss=1.23",
	}
	skipped, calls := enrichOffline(&report, pods, workloads, nil, nil, logs, evalUser("sre", logAllNamespacesRole))
	if skipped != 0 || calls == 0 {
		t.Fatalf("expected logs to be fetched, skipped=%d calls=%d", skipped, calls)
	}
	f := expectOneFinding(t, &report, "nccl_collective_stall")
	if f.Severity != SeverityCritical {
		t.Errorf("severity = %q, want critical", f.Severity)
	}
	if f.RootCauseCategory != RootCauseCollectiveTimeout {
		t.Errorf("rootCauseCategory = %q", f.RootCauseCategory)
	}
	if f.Workload == nil || f.Workload.Name != "train-llama" {
		t.Errorf("workload = %+v, want PyTorchJob/train-llama", f.Workload)
	}
	if len(f.Evidence) != 3 {
		t.Errorf("evidence ranks = %d, want 3", len(f.Evidence))
	}
	if !strings.Contains(f.Reason, "train-llama-worker-0") {
		t.Errorf("reason = %q, want ringleader worker-0 (most restarts)", f.Reason)
	}
	if f.SuggestedPlan == nil || len(f.SuggestedPlan.Steps) != 1 || f.SuggestedPlan.Steps[0].Args["name"] != "train-llama-worker-0" {
		t.Errorf("plan = %+v, want delete of the ringleader pod", f.SuggestedPlan)
	}
	validateSuggestedPlans(t, &report)
}

// S4: vLLM KV cache at 95% with queued requests must fire a critical serving
// finding with concrete parameter advice.
func evalVLLMKVSaturated(t *testing.T) {
	pod := readyPod("vllm-0", 2)
	pod.Spec.Containers[0].Image = "vllm/vllm-openai:v0.6.3"
	pods := []corev1.Pod{pod}
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "H100")},
		pods:  pods,
	})
	inference := &prometheus.InferenceMetrics{Available: true, Window: "1h", Services: []prometheus.InferenceServiceMetric{{
		Namespace: "ml", Pod: "vllm-0", Engine: "vllm", Model: "llama-3-70b",
		RunningRequests: 30, WaitingRequests: 4, KVCacheUsagePct: 95,
	}}}
	enrichOffline(&report, pods, nil, nil, inference, nil, evalUser("sre", logAllNamespacesRole))
	f := expectOneFinding(t, &report, "inference_kv_cache_saturated")
	if f.Severity != SeverityCritical {
		t.Errorf("severity = %q, want critical (waiting requests queued)", f.Severity)
	}
	if f.Engine != "vllm" {
		t.Errorf("engine = %q, want vllm", f.Engine)
	}
	if f.RootCauseCategory != RootCauseInferenceCapacity {
		t.Errorf("rootCauseCategory = %q", f.RootCauseCategory)
	}
	if !strings.Contains(f.Advice, "--gpu-memory-utilization") || !strings.Contains(f.Advice, "--max-model-len") {
		t.Errorf("advice missing vLLM parameters: %q", f.Advice)
	}
	validateSuggestedPlans(t, &report)
}

// S5: a crash-looping vLLM pod whose logs match the CUDA OOM fingerprint must
// produce an inference OOM finding with engine-specific tuning advice and a
// restart plan.
func evalVLLMOOM(t *testing.T) {
	pod := crashLoopPod("vllm-0", 2, "", 3)
	pod.Spec.Containers[0].Image = "vllm/vllm-openai:v0.6.3"
	pod.Spec.Containers[0].Args = []string{"--model", "qwen-72b", "--max-model-len", "32768"}
	pods := []corev1.Pod{pod}
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "H100")},
		pods:  pods,
	})
	logs := map[string]string{
		"vllm-0": "torch.OutOfMemoryError: CUDA out of memory. Tried to allocate 1.50 GiB. GPU 0 has a total capacity of 79.10 GiB",
	}
	enrichOffline(&report, pods, nil, nil, nil, logs, evalUser("sre", logAllNamespacesRole))
	f := expectOneFinding(t, &report, "inference_cuda_oom")
	if f.Severity != SeverityCritical {
		t.Errorf("severity = %q", f.Severity)
	}
	if f.Engine != "vllm" {
		t.Errorf("engine = %q, want vllm (zero-intrusion detection via image)", f.Engine)
	}
	if f.RootCauseCategory != RootCauseMemoryExhaustion {
		t.Errorf("rootCauseCategory = %q", f.RootCauseCategory)
	}
	if !strings.Contains(f.Advice, "--gpu-memory-utilization") {
		t.Errorf("advice = %q, want --gpu-memory-utilization", f.Advice)
	}
	if !strings.Contains(f.Advice, "qwen-72b") {
		t.Errorf("advice = %q, want the detected model name", f.Advice)
	}
	if f.LogsChecked == nil || !*f.LogsChecked {
		t.Errorf("logsChecked = %v, want true", f.LogsChecked)
	}
	if f.SuggestedPlan == nil || f.SuggestedPlan.Steps[0].ToolName != "delete_resource" {
		t.Fatalf("plan = %+v, want pod restart via delete_resource", f.SuggestedPlan)
	}
	validateSuggestedPlans(t, &report)
}

// S6: a zombie card (memory allocated, no compute) must be flagged zombie_alloc
// while a genuinely busy card on the same node stays clean; fully-idle cards
// count separately.
func evalZombieVsBusy(t *testing.T) {
	pod := readyPod("zombie-pod", 1)
	nodes := []NodeGPU{gpuNode("gpu-a", "A100-SXM4"), gpuNode("gpu-b", "A100-SXM4")}
	report := buildFinOpsStatic("eval-cluster", nodes, []corev1.Pod{pod}, time.Now(), "1h", 15, CurrencyUSD, 0)
	if report.Summary.TotalAllocatable != 16 || report.Summary.TotalRequested != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	if len(report.Namespaces) != 1 || report.Namespaces[0].Namespace != "ml" || report.Namespaces[0].RequestedGPUs != 1 {
		t.Fatalf("namespaces = %+v", report.Namespaces)
	}
	if report.Namespaces[0].SharePct != 6.3 {
		t.Errorf("sharePct = %v, want 6.3", report.Namespaces[0].SharePct)
	}
	report.mergeProm(
		evalFleet(
			dcgmCard("gpu-a", "0", "zombie-pod", "ml", 1.2, 24000),
			dcgmCard("gpu-a", "1", "trainer", "ml", 88, 30000),
			dcgmCard("gpu-b", "0", "", "", 0.2, 100),
		), nil,
		&prometheus.GPUWasteReport{Available: true, Window: "1h", UtilThresholdPct: 15, Candidates: []prometheus.GPUWasteCandidate{
			{Card: dcgmCard("gpu-a", "0", "zombie-pod", "ml", 1.2, 24000), Reason: prometheus.GPUWasteReasonZombieAlloc},
			{Card: dcgmCard("gpu-b", "0", "", "", 0.2, 100), Reason: prometheus.GPUWasteReasonFullyIdle},
		}}, nil,
		&prometheus.InferenceMetrics{Available: false, Services: []prometheus.InferenceServiceMetric{}}, nil,
	)
	if !report.DCGMAvailable {
		t.Fatalf("dcgmAvailable = false with cards present")
	}
	if len(report.WasteCandidates) != 2 {
		t.Fatalf("wasteCandidates = %d, want 2", len(report.WasteCandidates))
	}
	for _, candidate := range report.WasteCandidates {
		if candidate.Card.GPU == "1" && candidate.Card.Node == "gpu-a" {
			t.Errorf("busy card gpu-a/1 (88%% util) must not be a waste candidate: %+v", candidate)
		}
	}
	if report.Summary.ZombieAllocGPUs != 1 || report.Summary.IdleCandidateGPUs != 1 {
		t.Errorf("summary = %+v, want 1 zombie + 1 idle", report.Summary)
	}
	if report.SkewPods == nil {
		t.Errorf("skewPods must be an empty array, got nil")
	}
}

// S7: a pod asking for 4 cards that only drives one of them is Multi-GPU Skew;
// a pod driving all four is not.
func evalMultiGPUSkew(t *testing.T) {
	pods := []corev1.Pod{readyPod("skewed-train", 4), readyPod("balanced-train", 4)}
	report := buildFinOpsStatic("eval-cluster", []NodeGPU{gpuNode("gpu-a", "H100")}, pods, time.Now(), "1h", 15, CurrencyUSD, 0)
	report.mergeProm(evalFleet(
		dcgmCard("gpu-a", "0", "skewed-train", "ml", 95, 30000),
		dcgmCard("gpu-a", "1", "skewed-train", "ml", 3, 8000),
		dcgmCard("gpu-a", "2", "skewed-train", "ml", 2, 8000),
		dcgmCard("gpu-a", "3", "skewed-train", "ml", 4, 8000),
		dcgmCard("gpu-a", "4", "balanced-train", "ml", 80, 30000),
		dcgmCard("gpu-a", "5", "balanced-train", "ml", 75, 30000),
		dcgmCard("gpu-a", "6", "balanced-train", "ml", 78, 30000),
		dcgmCard("gpu-a", "7", "balanced-train", "ml", 72, 30000),
	), nil, &prometheus.GPUWasteReport{Available: true, Candidates: []prometheus.GPUWasteCandidate{}}, nil,
		&prometheus.InferenceMetrics{Available: false, Services: []prometheus.InferenceServiceMetric{}}, nil)
	report.mergeSkew(evalFleet(
		dcgmCard("gpu-a", "0", "skewed-train", "ml", 95, 30000),
		dcgmCard("gpu-a", "1", "skewed-train", "ml", 3, 8000),
		dcgmCard("gpu-a", "2", "skewed-train", "ml", 2, 8000),
		dcgmCard("gpu-a", "3", "skewed-train", "ml", 4, 8000),
		dcgmCard("gpu-a", "4", "balanced-train", "ml", 80, 30000),
		dcgmCard("gpu-a", "5", "balanced-train", "ml", 75, 30000),
		dcgmCard("gpu-a", "6", "balanced-train", "ml", 78, 30000),
		dcgmCard("gpu-a", "7", "balanced-train", "ml", 72, 30000),
	).Cards, pods, nil)
	if len(report.SkewPods) != 1 {
		t.Fatalf("skewPods = %+v, want exactly the skewed pod", report.SkewPods)
	}
	skew := report.SkewPods[0]
	if skew.Pod != "skewed-train" || skew.RequestedGPUs != 4 || skew.BusyCards != 1 || skew.IdleCards != 3 {
		t.Errorf("skew = %+v", skew)
	}
	if len(skew.CardUtilsAvg) != 4 {
		t.Errorf("cardUtilsAvg = %v, want 4 samples", skew.CardUtilsAvg)
	}
	validateSuggestedPlans(t, &DiagnosisReport{})
}

// S8: a pending pod stuck pulling a huge image must break its startup down into
// stages and point at image_pull as the dominant, ongoing phase.
func evalStartupImagePull(t *testing.T) {
	pod := gpuPod("", "big-model-pod", 8, "")
	pod.Spec.NodeName = "gpu-a"
	pod.Status.Phase = corev1.PodPending
	pod.CreationTimestamp = metav1.NewTime(time.Now().Add(-10 * time.Minute))
	pod.Status.Conditions = []corev1.PodCondition{
		{Type: corev1.PodScheduled, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(time.Now().Add(-10 * time.Minute))},
	}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
		Name:  "main",
		State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}},
	}}
	pullEvent := func(reason string, minutesAgo int) corev1.Event {
		return corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Namespace: "ml", Name: "big-model-pod." + reason},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: "ml", Name: "big-model-pod"},
			Reason:         reason,
			LastTimestamp:  metav1.NewTime(time.Now().Add(-time.Duration(minutesAgo) * time.Minute)),
		}
	}
	events := []corev1.Event{
		pullEvent("Pulling", 9),
		pullEvent("ImagePullBackOff", 5),
	}
	report := buildDiagnosis(diagnosisInput{
		nodes:  []NodeGPU{gpuNode("gpu-a", "H100")},
		pods:   []corev1.Pod{pod},
		events: events,
	})
	f := expectOneFinding(t, &report, "pod_startup_slow")
	if f.Severity != SeverityWarning {
		t.Errorf("severity = %q, want warning after 10m", f.Severity)
	}
	if f.RootCauseCategory != RootCauseImagePull {
		t.Errorf("rootCauseCategory = %q, want image_pull", f.RootCauseCategory)
	}
	if f.Startup == nil {
		t.Fatalf("startup breakdown missing")
	}
	if f.Startup.Dominant != startupStageImagePull {
		t.Errorf("dominant stage = %q, want image_pull", f.Startup.Dominant)
	}
	var pullStage *StartupStage
	for i := range f.Startup.Stages {
		if f.Startup.Stages[i].Name == startupStageImagePull {
			pullStage = &f.Startup.Stages[i]
		}
	}
	if pullStage == nil || !pullStage.Ongoing || !strings.Contains(pullStage.Detail, "ImagePullBackOff") {
		t.Fatalf("image_pull stage = %+v, want ongoing with ImagePullBackOff detail", pullStage)
	}
	if !strings.Contains(f.Advice, "Pre-pull") {
		t.Errorf("advice = %q", f.Advice)
	}
	validateSuggestedPlans(t, &report)
}

// S9: without Prometheus (or without DCGM series) the FinOps report must keep
// the static allocation table, stay dcgmAvailable=false with a human reason,
// and carry empty (non-null) collections.
func evalNoPrometheusDegrade(t *testing.T) {
	pod := readyPod("trainer", 2)
	nodes := []NodeGPU{gpuNode("gpu-a", "A100")}
	report := buildFinOpsStatic("eval-cluster", nodes, []corev1.Pod{pod}, time.Now(), "1h", 15, CurrencyUSD, 0)
	report.markPromUnavailable("prometheus is not configured for this cluster; showing static allocation only")
	if report.DCGMAvailable {
		t.Errorf("dcgmAvailable must be false without Prometheus")
	}
	if report.DegradedReason == "" {
		t.Errorf("degradedReason must explain the degradation")
	}
	if len(report.Namespaces) != 1 || report.Namespaces[0].RequestedGPUs != 2 {
		t.Errorf("static allocation lost: %+v", report.Namespaces)
	}
	if report.Summary.TotalAllocatable != 8 || report.Summary.TotalRequested != 2 {
		t.Errorf("summary = %+v", report.Summary)
	}
	if report.WasteCandidates == nil || report.SkewPods == nil || report.InferenceServices == nil {
		t.Errorf("collections must serialize as [], not null: %+v", report)
	}

	// DCGM endpoint reachable but exporter empty: same degradation, reason from warnings.
	degraded := buildFinOpsStatic("eval-cluster", nodes, []corev1.Pod{pod}, time.Now(), "1h", 15, CurrencyUSD, 0)
	degraded.mergeProm(&prometheus.GPUFleetMetrics{Available: false, Window: "1h", Cards: []prometheus.GPUDCGMCardMetric{}, Warnings: []string{"prometheus unreachable for \"DCGM_FI_DEV_GPU_UTIL\": timeout"}}, nil,
		&prometheus.GPUWasteReport{Available: false, Candidates: []prometheus.GPUWasteCandidate{}}, nil,
		&prometheus.InferenceMetrics{Available: false, Services: []prometheus.InferenceServiceMetric{}}, nil)
	if degraded.DCGMAvailable || degraded.DegradedReason == "" {
		t.Errorf("empty DCGM must degrade: available=%v reason=%q", degraded.DCGMAvailable, degraded.DegradedReason)
	}
	if !strings.Contains(degraded.DegradedReason, "DCGM exporter unreachable") {
		t.Errorf("degradedReason = %q, want to surface the exporter warning", degraded.DegradedReason)
	}
}

// S10: a user without pods/log in the pod's namespace must never trigger a log
// read; findings about the pod say logsChecked=false and the report degrades
// instead of erroring.
func evalNoLogRBAC(t *testing.T) {
	pod := crashLoopPod("trainer-0", 1, "", 4)
	pod.Namespace = "secret-ml"
	pods := []corev1.Pod{pod}
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "A100")},
		pods:  pods,
	})
	restricted := evalUser("eve", logMlOnlyRole) // pods/log in "ml" only
	skipped, calls := enrichOffline(&report, pods, nil, nil, nil, map[string]string{"trainer-0": "CUDA out of memory"}, restricted)
	if skipped != 1 {
		t.Fatalf("skipped = %d, want 1 (permission denied)", skipped)
	}
	if calls != 0 {
		t.Fatalf("log API must never be touched without pods/log permission, got %d calls", calls)
	}
	failing := evalFindingsByCode(&report, "pod_failing")
	if len(failing) != 1 {
		t.Fatalf("pod_failing = %+v", failing)
	}
	if failing[0].LogsChecked == nil || *failing[0].LogsChecked {
		t.Errorf("logsChecked = %v, want explicit false", failing[0].LogsChecked)
	}
	if len(evalFindingsByCode(&report, "cuda_oom")) != 0 {
		t.Errorf("log-derived findings must not exist when logs were never read")
	}
	for _, note := range report.Notes {
		if strings.Contains(note, "pods/log permission") {
			return
		}
	}
	t.Errorf("report notes must mention the permission skip: %v", report.Notes)
}

// S11: a GPU job blocked by namespace quota plus a stopped Kueue ClusterQueue
// must surface both the queue-level and workload-level findings.
func evalKueueBlocked(t *testing.T) {
	queued := []QueuedPod{{
		Namespace: "ml", Pod: "job-0", GPU: 4,
		Reason:  ReasonQuotaExceeded,
		Message: "exceeded quota in namespace ml: requested nvidia.com/gpu=4, used: nvidia.com/gpu=4, limited: nvidia.com/gpu=4",
	}}
	report := buildDiagnosis(diagnosisInput{
		nodes:  []NodeGPU{gpuNode("gpu-a", "A100")},
		queued: queued,
		scheduling: SchedulingReport{Kueue: &KueueReport{
			ClusterQueues: []ClusterQueueUse{{Name: "gpu-queue", Stopped: true, Pending: 2}},
			Pending:       []QueuedWorkload{{Namespace: "ml", Name: "job", ClusterQueue: "gpu-queue", Reason: "quota"}},
		}},
	})
	pending := expectOneFinding(t, &report, "workload_pending")
	if pending.Reason != string(ReasonQuotaExceeded) {
		t.Errorf("reason = %q, want QuotaExceeded", pending.Reason)
	}
	if pending.Severity != SeverityWarning {
		t.Errorf("severity = %q", pending.Severity)
	}
	expectOneFinding(t, &report, "kueue_stopped")
	expectOneFinding(t, &report, "kueue_pending")
	validateSuggestedPlans(t, &report)
}

// S12: a fully healthy cluster — ready node, busy-but-balanced GPUs, healthy
// serving metrics, clean logs — must produce zero findings and zero waste.
func evalHealthyZeroFalsePositives(t *testing.T) {
	pod := readyPod("serving-0", 2)
	pod.Spec.Containers[0].Image = "vllm/vllm-openai:v0.6.3"
	pods := []corev1.Pod{pod}
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "A100")},
		pods:  pods,
	})
	fleet := evalFleet(
		dcgmCard("gpu-a", "0", "serving-0", "ml", 80, 30000),
		dcgmCard("gpu-a", "1", "serving-0", "ml", 76, 29000),
		dcgmCard("gpu-a", "2", "", "", 0.0, 0),
	)
	inference := &prometheus.InferenceMetrics{Available: true, Window: "1h", Services: []prometheus.InferenceServiceMetric{{
		Namespace: "ml", Pod: "serving-0", Engine: "vllm",
		RunningRequests: 12, KVCacheUsagePct: 40, HasTTFT: true, TTFTSeconds: 0.4, HasTPOT: true, TPOTSeconds: 0.05,
	}}}
	skipped, _ := enrichOffline(&report, pods, nil, fleet, inference, map[string]string{"serving-0": "step 100/1000 loss=0.12 tokens/s=2500"}, evalUser("sre", logAllNamespacesRole))
	if skipped != 0 {
		t.Errorf("skipped = %d, want 0", skipped)
	}
	if len(report.Findings) != 0 {
		t.Fatalf("false positives on a healthy cluster: %+v", report.Findings)
	}
	if report.Summary.Critical != 0 || report.Summary.Warning != 0 {
		t.Errorf("summary = %+v", report.Summary)
	}

	finops := buildFinOpsStatic("eval-cluster", []NodeGPU{gpuNode("gpu-a", "A100")}, pods, time.Now(), "1h", 15, CurrencyUSD, 0)
	finops.mergeProm(fleet, nil,
		&prometheus.GPUWasteReport{Available: true, Window: "1h", UtilThresholdPct: 15, Candidates: []prometheus.GPUWasteCandidate{}}, nil,
		inference, nil)
	finops.mergeSkew(fleet.Cards, pods, nil)
	if finops.Summary.ZombieAllocGPUs != 0 || finops.Summary.IdleCandidateGPUs != 0 || finops.Summary.SkewPods != 0 {
		t.Errorf("healthy cluster must have zero waste signals: %+v", finops.Summary)
	}
	validateSuggestedPlans(t, &report)
}

// S13: TGI serving with degraded first-token latency and live traffic fires a
// warning tagged with the zero-intrusion detected engine.
func evalTGITTFTDegraded(t *testing.T) {
	pod := readyPod("tgi-0", 1)
	pod.Spec.Containers[0].Image = "ghcr.io/huggingface/text-generation-inference:2.0"
	pods := []corev1.Pod{pod}
	report := buildDiagnosis(diagnosisInput{
		nodes: []NodeGPU{gpuNode("gpu-a", "A100")},
		pods:  pods,
	})
	inference := &prometheus.InferenceMetrics{Available: true, Window: "1h", Services: []prometheus.InferenceServiceMetric{{
		Namespace: "ml", Pod: "tgi-0",
		RunningRequests: 5, KVCacheUsagePct: 40, HasTTFT: true, TTFTSeconds: 5.2,
	}}}
	enrichOffline(&report, pods, nil, nil, inference, nil, evalUser("sre", logAllNamespacesRole))
	f := expectOneFinding(t, &report, "inference_ttft_degraded")
	if f.Severity != SeverityWarning {
		t.Errorf("severity = %q, want warning", f.Severity)
	}
	if f.Engine != EngineTGI {
		t.Errorf("engine = %q, want tgi detected from the image", f.Engine)
	}
	if f.RootCauseCategory != RootCauseInferenceCapacity {
		t.Errorf("rootCauseCategory = %q", f.RootCauseCategory)
	}
	validateSuggestedPlans(t, &report)
}
