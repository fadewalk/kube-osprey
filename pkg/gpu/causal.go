package gpu

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	corev1 "k8s.io/api/core/v1"
)

// Root cause categories attached to findings so the UI and the AI assistant can
// group evidence by what actually broke, instead of re-parsing free text.
const (
	RootCauseHardwareFault     = "hardware_fault"
	RootCauseSoftwareCUDA      = "software_cuda_error"
	RootCauseMemoryExhaustion  = "memory_exhaustion"
	RootCauseCollectiveTimeout = "collective_timeout"
	RootCauseInferenceCapacity = "inference_capacity"
	RootCauseImagePull         = "image_pull"
	RootCauseSchedulingWait    = "scheduling_wait"
	RootCauseModelLoad         = "model_load"
	RootCauseUnknownXid        = "unknown_xid"
)

// Inference serving engines recognised without any instrumentation. Detection
// walks container images, commands, args and env only.
const (
	EngineVLLM   = "vllm"
	EngineSGLang = "sglang"
	EngineTGI    = "tgi"
	EngineOllama = "ollama"
)

// ---------------------------------------------------------------------------
// Suggested change plans
// ---------------------------------------------------------------------------

// SuggestedPlanStep is one executable step of a suggested remediation. ToolName
// is restricted to the plan-mutation tools accepted by POST /api/v1/change-plans
// (pkg/ai planMutationTools) and Args must satisfy that tool's schema verbatim,
// so the frontend can submit the plan without rewriting anything.
type SuggestedPlanStep struct {
	ToolName    string            `json:"toolName"`
	Description string            `json:"description,omitempty"`
	Args        map[string]string `json:"args"`
}

// SuggestedChangePlan is a pre-filled remediation attached to a Finding.
type SuggestedChangePlan struct {
	Title   string              `json:"title"`
	Summary string              `json:"summary,omitempty"`
	Steps   []SuggestedPlanStep `json:"steps"`
}

// cordonNodePlan suggests patching spec.unschedulable on a faulty node — the
// Kubernetes-native equivalent of kubectl cordon.
func cordonNodePlan(node, cause string) *SuggestedChangePlan {
	const patch = `{"spec":{"unschedulable":true}}`
	return &SuggestedChangePlan{
		Title:   "Cordon node " + node,
		Summary: cause + " Cordon the node so no new GPU workload lands on the faulty card, then drain and open a hardware ticket.",
		Steps: []SuggestedPlanStep{{
			ToolName:    "patch_resource",
			Description: "Mark node " + node + " unschedulable (cordon).",
			Args: map[string]string{
				"kind":       "Node",
				"name":       node,
				"patch":      string(patch),
				"patch_type": "strategic",
			},
		}},
	}
}

// restartPodPlan suggests deleting a pod so its controller recreates it — the
// safest one-step remediation for a wedged rank or an OOM'd worker.
func restartPodPlan(namespace, pod, cause string) *SuggestedChangePlan {
	return &SuggestedChangePlan{
		Title:   "Restart pod " + namespace + "/" + pod,
		Summary: cause + " Deleting the pod lets its controller recreate it with a fresh GPU context.",
		Steps: []SuggestedPlanStep{{
			ToolName:    "delete_resource",
			Description: "Delete pod " + namespace + "/" + pod + " to restart it.",
			Args: map[string]string{
				"kind":      "Pod",
				"name":      pod,
				"namespace": namespace,
			},
		}},
	}
}

// ---------------------------------------------------------------------------
// NVIDIA Xid fingerprint dictionary
// ---------------------------------------------------------------------------

// xidEntry is one known Xid error class. Hardware entries mean the card or its
// link failed and the node must be isolated; software entries mean the CUDA
// program (or driver/user-space stack) misbehaved and the hardware is fine.
type xidEntry struct {
	code     int
	severity string
	category string
	summary  string
	advice   string
}

var xidFingerprints = map[int]xidEntry{
	// Hardware / unrecoverable: the card is unreliable or gone.
	48: {48, SeverityCritical, RootCauseHardwareFault, "GPU double-bit ECC error",
		"Unrecoverable memory fault. Isolate the node (cordon + drain) and open a hardware ticket; the card needs service."},
	63: {63, SeverityCritical, RootCauseHardwareFault, "GPU row remapping failure",
		"The GPU could not remap failing memory rows. Isolate the node and schedule hardware service."},
	64: {64, SeverityCritical, RootCauseHardwareFault, "GPU row remapping degraded",
		"Memory rows are degrading beyond the remap budget. Isolate the node and schedule hardware service."},
	74: {74, SeverityCritical, RootCauseHardwareFault, "NVLink error",
		"An NVLink/fabric edge failed. Isolate the node; multi-GPU jobs on this node will keep corrupting or hanging."},
	79: {79, SeverityCritical, RootCauseHardwareFault, "GPU has fallen off the bus",
		"The card dropped off PCIe and will not return without a reset. Isolate the node and open a hardware ticket."},
	95: {95, SeverityCritical, RootCauseHardwareFault, "GPU microcontroller (GSP) fault",
		"The GSP firmware hit an unrecoverable error. Isolate the node; expect the GPU to require a reset or replacement."},
	// Software / CUDA programming errors: no hardware repair warranted.
	13: {13, SeverityCritical, RootCauseSoftwareCUDA, "Graphics engine exception",
		"Almost always an application bug (illegal memory access or bad operator). No hardware repair needed: fix the kernel/operator, clear the fault and restart the job."},
	31: {31, SeverityWarning, RootCauseSoftwareCUDA, "GPU memory page fault (MMU fault)",
		"Typically a CUDA program bug such as an out-of-bounds access. Hardware is fine: check the model operator and memory bounds, then restart the task."},
	43: {43, SeverityWarning, RootCauseSoftwareCUDA, "GPU stopped processing (user-mode fault)",
		"A user-mode submission failed. No hardware repair needed: check the CUDA driver/user-space versions and restart the task."},
	45: {45, SeverityCritical, RootCauseSoftwareCUDA, "Preemptive cleanup of a stuck GPU channel",
		"A kernel hung and the driver preempted it. Hardware is fine: check the model code for deadlock/hang and restart the job."},
}

// The optional parenthesized segment swallows the NVIDIA kernel PCI-slot
// context ("Xid (PCI:0000:18:00.0): 79") so the capture lands on the error
// code, never on the address digits inside the parentheses.
var xidPattern = regexp.MustCompile(`(?i)\bXid\b[\s:]*(?:\([^)]*\)\s*:?\s*)?\(?(\d+)\)?`)

// extractXids pulls every Xid number mentioned in a text, deduplicated and
// ascending.
func extractXids(text string) []int {
	matches := xidPattern.FindAllStringSubmatch(text, -1)
	seen := map[int]bool{}
	out := make([]int, 0, len(matches))
	for _, m := range matches {
		code, err := strconv.Atoi(m[1])
		if err != nil || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	sort.Ints(out)
	return out
}

// classifyXids returns the dictionary entries for the codes, unknown codes
// synthesized as a cautious warning.
func classifyXids(codes []int) []xidEntry {
	out := make([]xidEntry, 0, len(codes))
	for _, code := range codes {
		if entry, ok := xidFingerprints[code]; ok {
			out = append(out, entry)
			continue
		}
		out = append(out, xidEntry{
			code:     code,
			severity: SeverityWarning,
			category: RootCauseUnknownXid,
			summary:  fmt.Sprintf("Xid %d (not in the known fingerprint dictionary)", code),
			advice:   "Look up the code in the NVIDIA Xid reference before deciding between hardware service and a workload fix.",
		})
	}
	return out
}

// xidSite names one place an Xid fingerprint was observed.
type xidSite struct {
	kind      string // condition | event | container | log | dcgm
	ref       string
	node      string
	namespace string
	pod       string
	workload  *WorkloadRef
	text      string
	count     int32
	lastSeen  string
}

// xidFindingFor turns one site into a structured finding. When a text mentions
// both hardware- and software-class codes, the hardware classification wins —
// the operator must treat the node as suspect either way.
func xidFindingFor(site xidSite) (Finding, bool) {
	codes := extractXids(site.text)
	if len(codes) == 0 {
		return Finding{}, false
	}
	entries := classifyXids(codes)
	hardware := false
	var worst xidEntry
	for _, entry := range entries {
		if entry.category == RootCauseHardwareFault {
			hardware = true
		}
		if worst.summary == "" || severityRank(entry.severity) < severityRank(worst.severity) {
			worst = entry
		}
	}
	category := worst.category
	if hardware {
		category = RootCauseHardwareFault
	}

	f := Finding{
		Severity:          worst.severity,
		Category:          CategoryHardware,
		Code:              "xid_software_error",
		Namespace:         site.namespace,
		Pod:               site.pod,
		Node:              site.node,
		Workload:          site.workload,
		Xids:              codes,
		RootCauseCategory: category,
		Reason:            worst.summary,
		Advice:            worst.advice,
		Evidence: []FindingEvidence{{
			Kind:     site.kind,
			Ref:      site.ref,
			Message:  strings.TrimSpace(site.text),
			Count:    site.count,
			LastSeen: site.lastSeen,
		}},
	}
	if hardware {
		f.Code = "xid_hardware_fault"
	}
	switch {
	case hardware && site.node != "":
		f.SuggestedPlan = cordonNodePlan(site.node, worst.summary+".")
		f.Actions = []string{"cordon_node", "drain_gpu_workloads", "open_vendor_ticket", "collect_diagnostics"}
	case !hardware && site.pod != "" && worst.severity == SeverityCritical:
		f.SuggestedPlan = restartPodPlan(site.namespace, site.pod, worst.summary+".")
		f.Actions = []string{"fix_cuda_operator", "restart_job", "inspect_pod_logs"}
	default:
		f.Actions = []string{"fix_cuda_operator", "restart_job", "inspect_pod_logs"}
	}
	return f, true
}

// addCausalXidFindings scans the public K8s surface — node conditions, events
// and container termination messages — for Xid fingerprints. It is deterministic
// so offline snapshots and the fleet roll-up see the same findings.
func addCausalXidFindings(nodes []NodeGPU, pods []corev1.Pod, events []corev1.Event, workloads map[string]*WorkloadRef, add func(Finding)) {
	for i := range nodes {
		n := &nodes[i]
		for _, hc := range n.Health {
			site := xidSite{
				kind:     "condition",
				ref:      n.Name + "/" + hc.Type,
				node:     n.Name,
				text:     hc.Reason + " " + hc.Message,
				lastSeen: hc.LastTransitionTime,
			}
			if f, ok := xidFindingFor(site); ok {
				add(f)
			}
		}
	}

	gpuNodes := make(map[string]bool, len(nodes))
	for i := range nodes {
		gpuNodes[nodes[i].Name] = true
	}
	gpuPods := make(map[string]bool, len(pods))
	for i := range pods {
		gpuPods[pods[i].Namespace+"/"+pods[i].Name] = true
	}
	for i := range events {
		event := &events[i]
		kind := event.InvolvedObject.Kind
		name := event.InvolvedObject.Name
		namespace := event.InvolvedObject.Namespace
		if kind == "Node" && !gpuNodes[name] {
			continue
		}
		if kind == "Pod" && !gpuPods[namespace+"/"+name] {
			continue
		}
		if kind != "Node" && kind != "Pod" {
			continue
		}
		site := xidSite{
			kind:      "event",
			ref:       eventRef(kind, namespace, name),
			text:      event.Reason + " " + event.Message,
			count:     event.Count,
			lastSeen:  formatEventTime(eventTime(event)),
			namespace: namespace,
		}
		if kind == "Node" {
			site.node = name
		} else {
			site.pod = name
			site.workload = workloads[namespace+"/"+name]
		}
		if f, ok := xidFindingFor(site); ok {
			add(f)
		}
	}

	for i := range pods {
		pod := &pods[i]
		workload := workloads[pod.Namespace+"/"+pod.Name]
		collect := func(statuses []corev1.ContainerStatus) {
			for j := range statuses {
				cs := &statuses[j]
				text := ""
				if terminated := cs.LastTerminationState.Terminated; terminated != nil {
					text = terminated.Message
				}
				if waiting := cs.State.Waiting; waiting != nil {
					text = strings.TrimSpace(text + " " + waiting.Message)
				}
				if text == "" {
					continue
				}
				site := xidSite{
					kind:      "container",
					ref:       pod.Namespace + "/" + pod.Name + ":" + cs.Name,
					namespace: pod.Namespace,
					pod:       pod.Name,
					workload:  workload,
					text:      text,
					count:     cs.RestartCount,
				}
				if f, ok := xidFindingFor(site); ok {
					add(f)
				}
			}
		}
		collect(pod.Status.InitContainerStatuses)
		collect(pod.Status.ContainerStatuses)
	}
}

// ---------------------------------------------------------------------------
// CUDA OOM and NCCL log fingerprints
// ---------------------------------------------------------------------------

var cudaOOMMarkers = []string{
	"cuda out of memory",
	"torch.outofmemoryerror",
	"cudamallocfailed",
	"hiperroroutofmemory",
	"cuda error: out of memory",
}

// ncclPattern pairs a human label with a regex. Strong matches alone justify a
// collective-stall finding; weak ones only count alongside rank divergence.
type ncclPattern struct {
	label  string
	re     *regexp.Regexp
	strong bool
}

var ncclPatterns = []ncclPattern{
	{label: "nccl_error", re: regexp.MustCompile(`(?i)\bnccl\b.{0,40}\b(error|invalid usage|unhandled|remote process exited)\b`), strong: true},
	{label: "collective_watchdog_timeout", re: regexp.MustCompile(`(?i)watchdog caught collective operation timeout`), strong: true},
	{label: "nccl_socket_timeout", re: regexp.MustCompile(`(?i)(socket timeout|nccl socket (send|recv) (failed|timeout))`), strong: true},
	{label: "connection_reset", re: regexp.MustCompile(`(?i)connection reset by peer`), strong: false},
	{label: "socket_error", re: regexp.MustCompile(`(?i)\bsocket error\b`), strong: false},
}

// logFingerprint is the distilled signal of one log pull. Only fingerprints —
// never raw logs — reach findings, so the public report never carries user text.
type logFingerprint struct {
	Xids       []int
	CUDAOOM    bool
	NCCLLabels []string
	NCCLStrong bool
}

func fingerprintLog(text string) logFingerprint {
	lower := strings.ToLower(text)
	fp := logFingerprint{Xids: extractXids(text)}
	for _, marker := range cudaOOMMarkers {
		if strings.Contains(lower, marker) {
			fp.CUDAOOM = true
			break
		}
	}
	for _, p := range ncclPatterns {
		if p.re.MatchString(text) {
			fp.NCCLLabels = append(fp.NCCLLabels, p.label)
			fp.NCCLStrong = fp.NCCLStrong || p.strong
		}
	}
	return fp
}

// ---------------------------------------------------------------------------
// Zero-intrusion inference engine detection
// ---------------------------------------------------------------------------

// engineHint matches lowercased container images, command/arg text and env
// name/value text.
type engineHint struct {
	engine     string
	substrings []string
	envPrefix  string
}

var inferenceEngineHints = []engineHint{
	{EngineVLLM, []string{"vllm/vllm-openai", "vllm serve", "vllm.entrypoints", "/vllm-workspace", "vllm:"}, "VLLM_"},
	{EngineSGLang, []string{"sglang", "sgl-router"}, "SGLANG_"},
	{EngineTGI, []string{"text-generation-inference", "text-generation-launcher", "huggingface/text-generation"}, "TGI_"},
	{EngineOllama, []string{"ollama/ollama", "ollama serve"}, "OLLAMA_"},
}

// detectInferenceEngine reports which serving engine a pod runs, by scanning
// container images, commands, args and environment names — no exec, no sidecar.
func detectInferenceEngine(pod *corev1.Pod) string {
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		cmd := strings.ToLower(c.Image + " " + strings.Join(c.Command, " ") + " " + strings.Join(c.Args, " "))
		for _, hint := range inferenceEngineHints {
			for _, s := range hint.substrings {
				if strings.Contains(cmd, s) {
					return hint.engine
				}
			}
		}
		for _, env := range c.Env {
			for _, hint := range inferenceEngineHints {
				if strings.HasPrefix(env.Name, hint.envPrefix) {
					return hint.engine
				}
			}
		}
	}
	return ""
}

// inferenceEngineMap maps "namespace/pod" to its detected engine.
func inferenceEngineMap(pods []corev1.Pod) map[string]string {
	out := make(map[string]string, len(pods))
	for i := range pods {
		if engine := detectInferenceEngine(&pods[i]); engine != "" {
			out[pods[i].Namespace+"/"+pods[i].Name] = engine
		}
	}
	return out
}

// extractModelName best-efforts the served model from launch args and env.
func extractModelName(pod *corev1.Pod) string {
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		args := c.Args
		for j, arg := range args {
			for _, flag := range []string{"--model", "--model-name", "--model-path"} {
				if arg == flag && j+1 < len(args) {
					return args[j+1]
				}
				if strings.HasPrefix(arg, flag+"=") {
					return strings.TrimPrefix(arg, flag+"=")
				}
			}
		}
		for _, env := range c.Env {
			if env.Name == "MODEL_NAME" && env.Value != "" {
				return env.Value
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Inference health findings
// ---------------------------------------------------------------------------

// Thresholds for serving health. They are deliberately conservative to keep
// healthy clusters at zero findings.
const (
	kvCacheSaturatedPct = 90.0
	kvCacheCriticalPct  = 98.0
	ttftDegradedSeconds = 2.0
	tpotDegradedSeconds = 0.2
)

// inferenceMetricFinding builds KV-cache / latency findings from one inference
// service snapshot.
func inferenceMetricFindings(svc prometheus.InferenceServiceMetric, engine string) []Finding {
	if engine == "" {
		engine = svc.Engine
	}
	var out []Finding
	withTraffic := svc.RunningRequests+svc.WaitingRequests > 0

	if svc.KVCacheUsagePct > kvCacheSaturatedPct {
		severity := SeverityWarning
		if svc.KVCacheUsagePct >= kvCacheCriticalPct || svc.WaitingRequests > 0 {
			severity = SeverityCritical
		}
		out = append(out, Finding{
			Severity:          severity,
			Category:          CategoryWorkload,
			Code:              "inference_kv_cache_saturated",
			Namespace:         svc.Namespace,
			Pod:               svc.Pod,
			Engine:            engine,
			RootCauseCategory: RootCauseInferenceCapacity,
			Reason:            fmt.Sprintf("KV cache at %.0f%%", svc.KVCacheUsagePct),
			Advice:            "The KV cache is nearly full; requests will queue or be rejected. Raise --gpu-memory-utilization (vLLM) / --mem-fraction-static (SGLang), or cap --max-model-len / --max-context-len to shrink per-request footprint.",
			Evidence: []FindingEvidence{{
				Kind:    "inference_metric",
				Ref:     svc.Namespace + "/" + svc.Pod,
				Message: fmt.Sprintf("kvCacheUsagePct=%.1f running=%.0f waiting=%.0f", svc.KVCacheUsagePct, svc.RunningRequests, svc.WaitingRequests),
			}},
			Actions: []string{"raise_gpu_memory_utilization", "cap_max_model_len", "scale_replicas"},
		})
	}
	if svc.HasTTFT && withTraffic && svc.TTFTSeconds > ttftDegradedSeconds {
		out = append(out, Finding{
			Severity:          SeverityWarning,
			Category:          CategoryWorkload,
			Code:              "inference_ttft_degraded",
			Namespace:         svc.Namespace,
			Pod:               svc.Pod,
			Engine:            engine,
			RootCauseCategory: RootCauseInferenceCapacity,
			Reason:            fmt.Sprintf("TTFT averaging %.1fs over the window", svc.TTFTSeconds),
			Advice:            "First-token latency is far above budget. Check KV cache pressure and queue depth first; consider smaller --max-num-seqs (vLLM) / --max-running-requests (SGLang) or more replicas.",
			Evidence: []FindingEvidence{{
				Kind:    "inference_metric",
				Ref:     svc.Namespace + "/" + svc.Pod,
				Message: fmt.Sprintf("ttftSeconds=%.2f running=%.0f waiting=%.0f", svc.TTFTSeconds, svc.RunningRequests, svc.WaitingRequests),
			}},
			Actions: []string{"inspect_queue_depth", "reduce_max_seqs", "scale_replicas"},
		})
	}
	if svc.HasTPOT && withTraffic && svc.TPOTSeconds > tpotDegradedSeconds {
		out = append(out, Finding{
			Severity:          SeverityWarning,
			Category:          CategoryWorkload,
			Code:              "inference_tpot_degraded",
			Namespace:         svc.Namespace,
			Pod:               svc.Pod,
			Engine:            engine,
			RootCauseCategory: RootCauseInferenceCapacity,
			Reason:            fmt.Sprintf("TPOT averaging %.0fms over the window", svc.TPOTSeconds*1000),
			Advice:            "Per-token latency is degraded; decode is likely contending for memory bandwidth. Reduce batch pressure or add replicas.",
			Evidence: []FindingEvidence{{
				Kind:    "inference_metric",
				Ref:     svc.Namespace + "/" + svc.Pod,
				Message: fmt.Sprintf("tpotSeconds=%.3f running=%.0f", svc.TPOTSeconds, svc.RunningRequests),
			}},
			Actions: []string{"reduce_batch_pressure", "scale_replicas"},
		})
	}
	return out
}

// oomFinding builds the CUDA OOM finding; engine pods get engine-specific
// parameter advice.
func oomFinding(namespace, pod string, workload *WorkloadRef, engine, model string, evidence []FindingEvidence) Finding {
	code := "cuda_oom"
	advice := "The container hit CUDA out-of-memory. Reduce per-GPU memory pressure: lower batch size, enable activation/gradient checkpointing, or request more cards."
	switch engine {
	case EngineVLLM:
		code = "inference_cuda_oom"
		advice = "vLLM ran out of GPU memory. Lower --gpu-memory-utilization (e.g. 0.85) or cap --max-model-len, then restart the pod."
	case EngineSGLang:
		code = "inference_cuda_oom"
		advice = "SGLang ran out of GPU memory. Lower --mem-fraction-static or cap --context-length, then restart the pod."
	case EngineTGI:
		code = "inference_cuda_oom"
		advice = "TGI ran out of GPU memory. Lower --max-batch-size / --max-input-length, or serve a quantized checkpoint, then restart the pod."
	case EngineOllama:
		code = "inference_cuda_oom"
		advice = "Ollama ran out of GPU memory. Use a smaller quantization (OLLAMA_ tags) or cap num_ctx, then restart the pod."
	}
	if model != "" {
		advice += " Model: " + model + "."
	}
	return Finding{
		Severity:          SeverityCritical,
		Category:          CategoryWorkload,
		Code:              code,
		Namespace:         namespace,
		Pod:               pod,
		Workload:          workload,
		Engine:            engine,
		RootCauseCategory: RootCauseMemoryExhaustion,
		Reason:            "CUDA out of memory",
		Advice:            advice,
		Evidence:          evidence,
		Actions:           []string{"reduce_memory_footprint", "restart_pod"},
		SuggestedPlan:     restartPodPlan(namespace, pod, "CUDA out of memory."),
	}
}

// ---------------------------------------------------------------------------
// NCCL / distributed-training stall aggregation
// ---------------------------------------------------------------------------

// rankSignal is the per-GPU-pod evidence used to detect a stalled collective.
type rankSignal struct {
	Namespace string
	Pod       string
	Node      string
	Restarts  int32
	FP        logFingerprint
	// CardUtilsAvg carries per-card window-average SM utilization when DCGM is
	// available; empty when it is not.
	CardUtilsAvg []float64
	Workload     *WorkloadRef
}

func (s *rankSignal) key() string { return s.Namespace + "/" + s.Pod }

// avgUtil returns the mean card utilization, has reports whether any card data exists.
func (s *rankSignal) avgUtil() (float64, bool) {
	if len(s.CardUtilsAvg) == 0 {
		return 0, false
	}
	sum := 0.0
	for _, v := range s.CardUtilsAvg {
		sum += v
	}
	return sum / float64(len(s.CardUtilsAvg)), true
}

// ncclCollectiveStallThreshold is the per-card SM utilization below which a
// rank counts as idle for the "all ranks idle" branch.
const ncclIdleUtilPct = 5.0

// ncclFindings aggregates per-rank evidence into one cross-pod finding per
// workload when the pattern says a collective is stalled: multiple ranks with
// NCCL fingerprints, restart divergence across ranks, or NCCL errors while every
// card sits below 5% utilization.
func ncclFindings(signals []rankSignal, add func(Finding)) {
	if len(signals) == 0 {
		return
	}
	groups := map[string][]*rankSignal{}
	order := []string{}
	for i := range signals {
		s := &signals[i]
		key := "pod:" + s.key()
		if s.Workload != nil {
			key = "workload:" + s.Workload.Namespace + "/" + s.Workload.Kind + "/" + s.Workload.Name
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], s)
	}
	sort.Strings(order)

	for _, key := range order {
		ranks := groups[key]
		strong, weak := 0, 0
		minRestarts, maxRestarts := int32(-1), int32(-1)
		withUtil, allIdle := 0, true
		for _, s := range ranks {
			if s.FP.NCCLStrong {
				strong++
			} else if len(s.FP.NCCLLabels) > 0 {
				weak++
			}
			if minRestarts < 0 || s.Restarts < minRestarts {
				minRestarts = s.Restarts
			}
			if s.Restarts > maxRestarts {
				maxRestarts = s.Restarts
			}
			if util, ok := s.avgUtil(); ok {
				withUtil++
				if util > ncclIdleUtilPct {
					allIdle = false
				}
			}
		}
		restartDivergence := len(ranks) >= 2 && maxRestarts-minRestarts >= 2
		qualified := strong >= 2 ||
			(strong >= 1 && restartDivergence) ||
			(strong >= 1 && weak >= 1 && withUtil > 0 && allIdle)
		if !qualified {
			continue
		}

		// The suspected ringleader is the rank that failed hardest: most
		// restarts, tie-broken by the lowest utilization.
		sort.Slice(ranks, func(i, j int) bool {
			if ranks[i].Restarts != ranks[j].Restarts {
				return ranks[i].Restarts > ranks[j].Restarts
			}
			ui, _ := ranks[i].avgUtil()
			uj, _ := ranks[j].avgUtil()
			return ui < uj
		})
		suspect := ranks[0]

		evidence := make([]FindingEvidence, 0, len(ranks))
		for _, s := range ranks {
			msg := fmt.Sprintf("restarts=%d nccl=%s", s.Restarts, strings.Join(s.FP.NCCLLabels, ","))
			if util, ok := s.avgUtil(); ok {
				msg += fmt.Sprintf(" avgUtil=%.1f%%", util)
			}
			if s.Node != "" {
				msg += " node=" + s.Node
			}
			evidence = append(evidence, FindingEvidence{
				Kind:    "log",
				Ref:     s.key(),
				Message: msg,
				Count:   s.Restarts,
			})
		}
		workload := suspect.Workload
		f := Finding{
			Severity:          SeverityCritical,
			Category:          CategoryWorkload,
			Code:              "nccl_collective_stall",
			Namespace:         suspect.Namespace,
			Workload:          workload,
			RootCauseCategory: RootCauseCollectiveTimeout,
			Reason: fmt.Sprintf("%d/%d ranks show NCCL/watchdog signals; suspected ringleader %s",
				strong+weak, len(ranks), suspect.key()),
			Advice:   "A collective operation is wedged: healthy ranks block on the failing one. Restart the stalled rank (or the whole job), then check NIC/GDR settings and NCCL_DEBUG output if it recurs.",
			Evidence: evidence,
			Actions:  []string{"restart_stalled_rank", "check_network_nic", "verify_nccl_env", "inspect_pod_logs"},
		}
		if suspect.Workload == nil {
			f.Pod = suspect.Pod
		}
		f.SuggestedPlan = restartPodPlan(suspect.Namespace, suspect.Pod,
			fmt.Sprintf("Suspected ringleader of the stalled collective (restarts=%d).", suspect.Restarts))
		add(f)
	}
}

// ---------------------------------------------------------------------------
// Pod startup breakdown
// ---------------------------------------------------------------------------

// StartupStage is one phase of bringing a GPU pod up.
type StartupStage struct {
	Name    string  `json:"name"` // scheduling_wait | image_pull | init_container | model_load | container_start
	Seconds float64 `json:"seconds"`
	Ongoing bool    `json:"ongoing,omitempty"`
	Detail  string  `json:"detail,omitempty"`
}

// StartupBreakdown explains where a GPU pod spends its startup time.
type StartupBreakdown struct {
	TotalSeconds float64        `json:"totalSeconds"`
	Dominant     string         `json:"dominant,omitempty"`
	Stages       []StartupStage `json:"stages"`
}

const (
	startupStageSchedulingWait = "scheduling_wait"
	startupStageImagePull      = "image_pull"
	startupStageInitContainer  = "init_container"
	startupStageModelLoad      = "model_load"
	startupStageContainerStart = "container_start"

	startupSlowInfo    = 180 * time.Second
	startupSlowWarning = 300 * time.Second
)

// podConditionTime returns the last-transition time of a True condition.
func podConditionTime(pod *corev1.Pod, condType corev1.PodConditionType) time.Time {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == condType && cond.Status == corev1.ConditionTrue && !cond.LastTransitionTime.IsZero() {
			return cond.LastTransitionTime.Time
		}
	}
	return time.Time{}
}

// latestContainerStart returns when the main container last started.
func latestContainerStart(pod *corev1.Pod) time.Time {
	startedAt := time.Time{}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Running != nil && !cs.State.Running.StartedAt.IsZero() {
			if startedAt.IsZero() || cs.State.Running.StartedAt.After(startedAt) {
				startedAt = cs.State.Running.StartedAt.Time
			}
		}
	}
	return startedAt
}

// pullStageFromEvents derives the image-pull window from kubelet events.
func pullStageFromEvents(pod *corev1.Pod, events []corev1.Event) (start, end time.Time, failing string) {
	for i := range events {
		event := &events[i]
		if event.InvolvedObject.Kind != "Pod" || event.InvolvedObject.Name != pod.Name || event.InvolvedObject.Namespace != pod.Namespace {
			continue
		}
		switch event.Reason {
		case "Pulling":
			if t := eventTime(event); t.After(start) {
				start = t
				end = time.Time{}
			}
		case "Pulled":
			if t := eventTime(event); t.After(end) {
				end = t
			}
		case "ErrImagePull", "ImagePullBackOff":
			failing = event.Reason
		}
	}
	return start, end, failing
}

// addPullStage appends the image-pull stage and advances the cursor.
func (b *StartupBreakdown) addPullStage(pod *corev1.Pod, events []corev1.Event, cursor *time.Time, now time.Time) {
	start, end, failing := pullStageFromEvents(pod, events)
	switch {
	case !start.IsZero() && !end.IsZero() && end.After(start):
		b.add(startupStageImagePull, end.Sub(start), false, "")
		if end.After(*cursor) {
			*cursor = end
		}
	case !start.IsZero():
		detail := "pull still running"
		if failing != "" {
			detail = failing
		}
		b.add(startupStageImagePull, now.Sub(start), true, detail)
		if start.After(*cursor) {
			*cursor = start
		}
	case pod.Status.Phase == corev1.PodPending && pod.Spec.NodeName != "":
		b.add(startupStageImagePull, now.Sub(*cursor), true, "no pull events; approximated from ContainerCreating")
	}
}

// addRunStages appends init-container and model-load stages.
func (b *StartupBreakdown) addRunStages(pod *corev1.Pod, engine string, cursor *time.Time, now time.Time) {
	for _, cs := range pod.Status.InitContainerStatuses {
		if t := cs.State.Terminated; t != nil && !t.StartedAt.IsZero() && !t.FinishedAt.IsZero() && t.FinishedAt.After(t.StartedAt.Time) {
			b.add(startupStageInitContainer, t.FinishedAt.Sub(t.StartedAt.Time), false, cs.Name)
			if t.FinishedAt.After(*cursor) {
				*cursor = t.FinishedAt.Time
			}
		}
		if cs.State.Running != nil && !cs.State.Running.StartedAt.IsZero() {
			b.add(startupStageInitContainer, now.Sub(cs.State.Running.StartedAt.Time), true, cs.Name)
		}
	}
	startedAt := latestContainerStart(pod)
	if startedAt.IsZero() {
		return
	}
	readyAt := podConditionTime(pod, corev1.PodReady)
	stage := startupStageContainerStart
	if engine != "" {
		stage = startupStageModelLoad
	}
	switch {
	case !podReady(pod):
		b.add(stage, now.Sub(startedAt), true, "")
	case !readyAt.IsZero() && readyAt.After(startedAt):
		b.add(stage, readyAt.Sub(startedAt), false, "")
	}
}

// startupBreakdown reconstructs the startup timeline of a pod from public API
// data: pod conditions, container statuses and kubelet events.
func startupBreakdown(pod *corev1.Pod, events []corev1.Event, engine string, now time.Time) *StartupBreakdown {
	if pod.CreationTimestamp.IsZero() {
		return nil
	}
	created := pod.CreationTimestamp.Time
	if now.Before(created) {
		return nil
	}
	readyAt := podConditionTime(pod, corev1.PodReady)
	ready := podReady(pod)
	if ready && (readyAt.IsZero() || !readyAt.After(created)) {
		return nil // started and finished quickly: nothing worth breaking down
	}
	breakdown := &StartupBreakdown{}
	cursor := created

	// Scheduling wait: creation -> PodScheduled=True.
	scheduledAt := podConditionTime(pod, corev1.PodScheduled)
	if pod.Spec.NodeName == "" {
		breakdown.add(startupStageSchedulingWait, now.Sub(created), true, "still unscheduled")
		cursor = now
	} else if !scheduledAt.IsZero() && scheduledAt.After(created) {
		breakdown.add(startupStageSchedulingWait, scheduledAt.Sub(created), false, "")
		cursor = scheduledAt
	}

	breakdown.addPullStage(pod, events, &cursor, now)
	breakdown.addRunStages(pod, engine, &cursor, now)

	if len(breakdown.Stages) == 0 {
		return nil
	}
	if ready {
		breakdown.TotalSeconds = readyAt.Sub(created).Seconds()
	} else {
		breakdown.TotalSeconds = now.Sub(created).Seconds()
	}
	dominant := ""
	var maxSeconds float64
	for _, stage := range breakdown.Stages {
		if stage.Seconds > maxSeconds {
			maxSeconds = stage.Seconds
			dominant = stage.Name
		}
	}
	breakdown.Dominant = dominant
	return breakdown
}

func (b *StartupBreakdown) add(name string, d time.Duration, ongoing bool, detail string) {
	b.Stages = append(b.Stages, StartupStage{
		Name:    name,
		Seconds: d.Seconds(),
		Ongoing: ongoing,
		Detail:  detail,
	})
}

func podReady(pod *corev1.Pod) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

// addStartupFindings emits pod_startup_slow findings for GPU pods that are
// pending or not yet ready long enough to warrant a look.
func addStartupFindings(pods []corev1.Pod, events []corev1.Event, workloads map[string]*WorkloadRef, engines map[string]string, now time.Time, add func(Finding)) {
	for i := range pods {
		pod := &pods[i]
		if pod.CreationTimestamp.IsZero() {
			continue
		}
		age := now.Sub(pod.CreationTimestamp.Time)
		if age < startupSlowInfo || podReady(pod) {
			continue
		}
		breakdown := startupBreakdown(pod, events, engines[pod.Namespace+"/"+pod.Name], now)
		if breakdown == nil {
			continue
		}
		severity := SeverityInfo
		if age >= startupSlowWarning {
			severity = SeverityWarning
		}
		var advice string
		switch breakdown.Dominant {
		case startupStageSchedulingWait:
			advice = "The pod has not been placed yet; check the GPU queue report for capacity, quota or taint blockers."
		case startupStageImagePull:
			advice = "Image delivery dominates startup. Pre-pull the image with a DaemonSet, check registry bandwidth, or use smaller base images."
		case startupStageInitContainer:
			advice = "Init containers dominate startup; review their commands and the volumes they mount."
		case startupStageModelLoad:
			advice = "Weight/model loading dominates startup. Check PVC/network storage read throughput or use a faster storage class."
		}
		evidence := make([]FindingEvidence, 0, len(breakdown.Stages))
		for _, stage := range breakdown.Stages {
			msg := fmt.Sprintf("%s: %.0fs", stage.Name, stage.Seconds)
			if stage.Ongoing {
				msg += " (ongoing)"
			}
			if stage.Detail != "" {
				msg += " — " + stage.Detail
			}
			evidence = append(evidence, FindingEvidence{Kind: "startup", Ref: pod.Namespace + "/" + pod.Name, Message: msg})
		}
		f := Finding{
			Severity:  severity,
			Category:  CategoryWorkload,
			Code:      "pod_startup_slow",
			Namespace: pod.Namespace,
			Pod:       pod.Name,
			Workload:  workloads[pod.Namespace+"/"+pod.Name],
			Engine:    engines[pod.Namespace+"/"+pod.Name],
			Reason:    fmt.Sprintf("startup at %.0fs, dominated by %s", breakdown.TotalSeconds, breakdown.Dominant),
			Advice:    advice,
			Evidence:  evidence,
			Actions:   []string{"inspect_startup_stage", "review_pod_events"},
			Startup:   breakdown,
		}
		switch breakdown.Dominant {
		case startupStageImagePull:
			f.RootCauseCategory = RootCauseImagePull
		case startupStageSchedulingWait:
			f.RootCauseCategory = RootCauseSchedulingWait
		case startupStageModelLoad:
			f.RootCauseCategory = RootCauseModelLoad
		}
		add(f)
	}
}

// addCausalFindings runs every public-data causal pass. It is called from
// buildDiagnosis so the fleet roll-up benefits from the same fingerprints.
func addCausalFindings(in diagnosisInput, add func(Finding)) {
	addCausalXidFindings(in.nodes, in.pods, in.events, in.workloads, add)

	engines := inferenceEngineMap(in.pods)
	now := time.Now()
	addStartupFindings(in.pods, in.events, in.workloads, engines, now, add)

	// CUDA OOM visible in termination messages (public state).
	for i := range in.pods {
		pod := &in.pods[i]
		engine := engines[pod.Namespace+"/"+pod.Name]
		for _, cs := range pod.Status.ContainerStatuses {
			text := ""
			if terminated := cs.LastTerminationState.Terminated; terminated != nil {
				text = terminated.Message
			}
			if !fingerprintLog(text).CUDAOOM {
				continue
			}
			add(oomFinding(pod.Namespace, pod.Name, in.workloads[pod.Namespace+"/"+pod.Name], engine, "", []FindingEvidence{{
				Kind:    "container",
				Ref:     pod.Namespace + "/" + pod.Name + ":" + cs.Name,
				Message: "last termination reported CUDA out-of-memory",
				Count:   cs.RestartCount,
			}}))
			break
		}
	}
}

// tagInferenceEngines stamps the detected engine onto existing findings about
// those pods, so pod_failing rows for a vLLM pod read as vLLM problems.
func tagInferenceEngines(findings []Finding, engines map[string]string) {
	if len(engines) == 0 {
		return
	}
	for i := range findings {
		f := &findings[i]
		if f.Engine != "" || f.Namespace == "" || f.Pod == "" {
			continue
		}
		if engine := engines[f.Namespace+"/"+f.Pod]; engine != "" {
			f.Engine = engine
		}
	}
}

// ---------------------------------------------------------------------------
// Per-user log fingerprint enrichment
// ---------------------------------------------------------------------------

const (
	diagnosisLogTailLines = 80
	diagnosisLogMaxBytes  = 16 * 1024
	maxDiagnosisLogPods   = 8
	logFetchConcurrency   = 4
	logFetchTimeout       = 3 * time.Second
	diagnosisPromTimeout  = 8 * time.Second
	diagnosisMetricWindow = "1h"
)

// logFetcher pulls the tail of one container's log. Production wires it to the
// Kubernetes API; tests inject fakes.
type logFetcher func(ctx context.Context, namespace, pod, container string, previous bool) (string, error)

// kubeLogFetcher reads the last diagnosisLogTailLines lines capped at
// diagnosisLogMaxBytes.
func kubeLogFetcher(cs *cluster.ClientSet) logFetcher {
	return func(ctx context.Context, namespace, pod, container string, previous bool) (string, error) {
		if cs == nil || cs.K8sClient == nil || cs.K8sClient.ClientSet == nil {
			return "", fmt.Errorf("kubernetes client is not initialized")
		}
		opts := &corev1.PodLogOptions{
			Container:  container,
			TailLines:  int64Ptr(diagnosisLogTailLines),
			LimitBytes: int64Ptr(diagnosisLogMaxBytes),
			Previous:   previous,
		}
		stream, err := cs.K8sClient.ClientSet.CoreV1().Pods(namespace).GetLogs(pod, opts).Stream(ctx)
		if err != nil {
			return "", err
		}
		defer func() { _ = stream.Close() }()
		data, err := io.ReadAll(io.LimitReader(stream, diagnosisLogMaxBytes))
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
}

func int64Ptr(v int64) *int64 { return &v }

// podLogSample is the result of one sampled log pull: identity plus the
// fingerprint. Raw log text is discarded immediately after matching.
type podLogSample struct {
	Namespace   string
	Pod         string
	Container   string
	Previous    bool
	Fingerprint logFingerprint
}

// selectLogCandidates ranks the GPU pods worth a log pull and caps the sample
// set. Pods that cannot have logs (never placed, no containers started) are
// never selected.
func selectLogCandidates(pods []corev1.Pod, findings []Finding) []corev1.Pod {
	// Workloads already implicated by a hardware/NCCL finding earn their pods a
	// boost, since log context there is worth the API cost.
	implicated := map[string]bool{}
	for _, f := range findings {
		if f.RootCauseCategory == RootCauseHardwareFault || f.RootCauseCategory == RootCauseCollectiveTimeout {
			if f.Namespace != "" && f.Pod != "" {
				implicated[f.Namespace+"/"+f.Pod] = true
			}
			if f.Workload != nil {
				implicated["workload:"+f.Workload.Namespace+"/"+f.Workload.Kind+"/"+f.Workload.Name] = true
			}
		}
	}

	type candidate struct {
		pod   *corev1.Pod
		score int
	}
	var candidates []candidate
	for i := range pods {
		pod := &pods[i]
		if pod.Spec.NodeName == "" {
			continue // never placed: no kubelet, no logs
		}
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			if len(pod.Status.ContainerStatuses) == 0 {
				continue
			}
		}
		score := 0
		if pod.Status.Phase == corev1.PodFailed {
			score += 3
		}
		if !podReady(pod) {
			score += 1
		}
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.State.Waiting != nil && isFailureWaitingReason(cs.State.Waiting.Reason) {
				score += 3
			}
			if cs.RestartCount > 0 {
				score += 2
			}
			if t := cs.LastTerminationState.Terminated; t != nil && isFailureTerminated(t) {
				score += 2
			}
		}
		if implicated[pod.Namespace+"/"+pod.Name] || implicated["workload:"+workloadGroupKey(pod)] {
			score += 2
		}
		if score <= 0 {
			continue
		}
		candidates = append(candidates, candidate{pod: pod, score: score})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].pod.Namespace+"/"+candidates[i].pod.Name < candidates[j].pod.Namespace+"/"+candidates[j].pod.Name
	})
	if len(candidates) > maxDiagnosisLogPods {
		candidates = candidates[:maxDiagnosisLogPods]
	}
	out := make([]corev1.Pod, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, *c.pod)
	}
	return out
}

func workloadGroupKey(pod *corev1.Pod) string {
	for _, ref := range pod.OwnerReferences {
		return pod.Namespace + "/" + ref.Kind + "/" + ref.Name
	}
	return pod.Namespace + "/" + "Pod" + "/" + pod.Name
}

// collectLogFingerprints pulls log tails for the sampled pods, enforcing pods/log
// RBAC per pod namespace and a bounded concurrency. It returns one sample per
// successfully fingerprinted pod and the number of pods skipped for missing
// permission; raw log text never leaves this function.
func collectLogFingerprints(ctx context.Context, user model.User, clusterName string, pods []corev1.Pod, fetch logFetcher) (samples []podLogSample, skippedForPermission int) {
	if len(pods) == 0 || fetch == nil {
		return nil, 0
	}
	sem := make(chan struct{}, logFetchConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := range pods {
		pod := &pods[i]
		if !rbac.CanAccess(user, string(common.Pods), string(common.VerbLog), clusterName, pod.Namespace) {
			mu.Lock()
			skippedForPermission++
			mu.Unlock()
			continue
		}
		container, previous := logTarget(pod)
		wg.Add(1)
		sem <- struct{}{}
		go func(pod *corev1.Pod, container string, previous bool) {
			defer wg.Done()
			defer func() { <-sem }()
			fetchCtx, cancel := context.WithTimeout(ctx, logFetchTimeout)
			defer cancel()
			text, err := fetch(fetchCtx, pod.Namespace, pod.Name, container, previous)
			if err != nil {
				return // transient API error: skip silently, the report degrades
			}
			sample := podLogSample{
				Namespace:   pod.Namespace,
				Pod:         pod.Name,
				Container:   container,
				Previous:    previous,
				Fingerprint: fingerprintLog(text),
			}
			mu.Lock()
			samples = append(samples, sample)
			mu.Unlock()
		}(pod, container, previous)
	}
	wg.Wait()
	sort.Slice(samples, func(i, j int) bool {
		return samples[i].Namespace+"/"+samples[i].Pod < samples[j].Namespace+"/"+samples[j].Pod
	})
	return samples, skippedForPermission
}

// logTarget picks the container and whether to read the previous instance:
// crash evidence lives in the previous container of a restarting workload.
func logTarget(pod *corev1.Pod) (container string, previous bool) {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Waiting != nil && isFailureWaitingReason(cs.State.Waiting.Reason) {
			return cs.Name, cs.RestartCount > 0
		}
		if t := cs.LastTerminationState.Terminated; t != nil && isFailureTerminated(t) {
			return cs.Name, true
		}
	}
	if len(pod.Status.ContainerStatuses) > 0 {
		return pod.Status.ContainerStatuses[0].Name, pod.Status.ContainerStatuses[0].RestartCount > 0
	}
	if len(pod.Spec.Containers) > 0 {
		return pod.Spec.Containers[0].Name, false
	}
	return "", false
}

// mergeDiagnosisEnrichment folds per-user, per-request signals into a report:
// DCGM XID evidence, inference metrics, log fingerprints and the NCCL
// aggregation. It never caches anything; the enriched report is built fresh per
// request so log-derived findings cannot leak across users.
func mergeDiagnosisEnrichment(report *DiagnosisReport, fleet *prometheus.GPUFleetMetrics, inference *prometheus.InferenceMetrics, samples []podLogSample, skippedForPermission int, pods []corev1.Pod, workloads map[string]*WorkloadRef) {
	add := func(f Finding) {
		mergeFinding(report, f)
	}

	// DCGM XID counters corroborate or surface hardware faults.
	if fleet != nil {
		for _, card := range fleet.Cards {
			code := int(card.XIDErrors)
			if code <= 0 {
				continue
			}
			site := xidSite{
				kind: "dcgm",
				ref:  card.Node + "/" + card.GPU,
				node: card.Node,
				text: fmt.Sprintf("DCGM_FI_DEV_XID_ERRORS=%d on GPU %s", code, card.GPU),
			}
			if f, ok := xidFindingFor(site); ok {
				add(f)
			}
		}
	}

	// Serving metrics.
	if inference != nil {
		engines := inferenceEngineMap(pods)
		for _, svc := range inference.Services {
			engine := svc.Engine
			if engine == "" || engine == "mixed" {
				engine = engines[svc.Namespace+"/"+svc.Pod]
			}
			for _, f := range inferenceMetricFindings(svc, engine) {
				add(f)
			}
		}
	}

	// Log fingerprints: Xid / CUDA OOM per pod, NCCL signals feed the aggregate.
	byPod := make(map[string]podLogSample, len(samples))
	for _, sample := range samples {
		byPod[sample.Namespace+"/"+sample.Pod] = sample
		pod, ok := podByKey(pods, sample.Namespace, sample.Pod)
		if !ok {
			continue
		}
		workload := workloads[sample.Namespace+"/"+sample.Pod]
		engine := detectInferenceEngine(&pod)
		if len(sample.Fingerprint.Xids) > 0 {
			site := xidSite{
				kind:      "log",
				ref:       sample.Namespace + "/" + sample.Pod + ":" + sample.Container,
				node:      pod.Spec.NodeName,
				namespace: sample.Namespace,
				pod:       sample.Pod,
				workload:  workload,
				text:      "pod log reports Xid " + intsToCSV(sample.Fingerprint.Xids),
			}
			if f, ok := xidFindingFor(site); ok {
				add(f)
			}
		}
		if sample.Fingerprint.CUDAOOM {
			add(oomFinding(sample.Namespace, sample.Pod, workload, engine, extractModelName(&pod), []FindingEvidence{{
				Kind:    "log",
				Ref:     sample.Namespace + "/" + sample.Pod + ":" + sample.Container,
				Message: "pod log matches CUDA out-of-memory fingerprint",
			}}))
		}
	}
	// NCCL aggregation: one cross-pod finding per implicated workload.
	var signals []rankSignal
	for i := range pods {
		pod := &pods[i]
		sample, ok := byPod[pod.Namespace+"/"+pod.Name]
		if !ok || len(sample.Fingerprint.NCCLLabels) == 0 {
			continue
		}
		utils, _ := podCardUtils(fleet, pod)
		signals = append(signals, rankSignal{
			Namespace:    pod.Namespace,
			Pod:          pod.Name,
			Node:         pod.Spec.NodeName,
			Restarts:     podRestarts(pod),
			FP:           sample.Fingerprint,
			CardUtilsAvg: utils,
			Workload:     workloads[pod.Namespace+"/"+pod.Name],
		})
	}
	ncclFindings(signals, add)

	if skippedForPermission > 0 {
		report.Notes = append(report.Notes,
			fmt.Sprintf("pod logs skipped for %d pod(s): missing pods/log permission", skippedForPermission))
	}

	recountSummary(report)
}

// mergeFinding strengthens an existing finding about the same subject, or
// appends a new one.
func mergeFinding(report *DiagnosisReport, f Finding) {
	for i := range report.Findings {
		existing := &report.Findings[i]
		if existing.Code == f.Code && existing.Node == f.Node && existing.Namespace == f.Namespace && existing.Pod == f.Pod {
			mergeXids(existing, f.Xids)
			existing.Evidence = append(existing.Evidence, f.Evidence...)
			if severityRank(f.Severity) < severityRank(existing.Severity) {
				existing.Severity = f.Severity
			}
			if existing.RootCauseCategory == "" {
				existing.RootCauseCategory = f.RootCauseCategory
			}
			if existing.SuggestedPlan == nil {
				existing.SuggestedPlan = f.SuggestedPlan
			}
			if existing.Engine == "" {
				existing.Engine = f.Engine
			}
			if existing.Advice == "" {
				existing.Advice = f.Advice
			}
			return
		}
	}
	report.Findings = append(report.Findings, f)
}

// recountSummary refreshes the severity roll-up after enrichment changed the
// finding list.
func recountSummary(report *DiagnosisReport) {
	summary := DiagnosisSummary{}
	for i := range report.Findings {
		switch report.Findings[i].Severity {
		case SeverityCritical:
			summary.Critical++
		case SeverityWarning:
			summary.Warning++
		default:
			summary.Info++
		}
	}
	report.Summary.Critical = summary.Critical
	report.Summary.Warning = summary.Warning
	report.Summary.Info = summary.Info
}

func mergeXids(f *Finding, xids []int) {
	if len(xids) == 0 {
		return
	}
	seen := map[int]bool{}
	for _, x := range f.Xids {
		seen[x] = true
	}
	for _, x := range xids {
		if !seen[x] {
			f.Xids = append(f.Xids, x)
		}
	}
	sort.Ints(f.Xids)
}

func podByKey(pods []corev1.Pod, namespace, name string) (corev1.Pod, bool) {
	for i := range pods {
		if pods[i].Namespace == namespace && pods[i].Name == name {
			return pods[i], true
		}
	}
	return corev1.Pod{}, false
}

func podRestarts(pod *corev1.Pod) int32 {
	var max int32
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.RestartCount > max {
			max = cs.RestartCount
		}
	}
	return max
}

// podCardUtils collects the window-average SM utilization of the cards a pod
// holds, keyed first by the DCGM pod label and then by node-side attribution.
func podCardUtils(fleet *prometheus.GPUFleetMetrics, pod *corev1.Pod) ([]float64, bool) {
	if fleet == nil {
		return nil, false
	}
	var utils []float64
	for _, card := range fleet.Cards {
		if !card.HasUtilAvg {
			continue
		}
		if card.Pod == pod.Name && (card.Namespace == "" || card.Namespace == pod.Namespace) {
			utils = append(utils, card.UtilAvg)
		}
	}
	if len(utils) == 0 {
		return nil, false
	}
	return utils, true
}

func intsToCSV(values []int) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, strconv.Itoa(v))
	}
	return strings.Join(parts, ", ")
}

// enrichDiagnosisLive is the production enrichment path for GET /gpu/diagnosis.
// Everything it adds is request-local: nothing enriched with user-scoped logs or
// cluster metrics is written into the shared snapshot cache.
func enrichDiagnosisLive(ctx context.Context, cs *cluster.ClientSet, user model.User, snap *clusterSnapshot, report *DiagnosisReport) {
	if cs == nil {
		return
	}
	var fleet *prometheus.GPUFleetMetrics
	var inference *prometheus.InferenceMetrics
	if cs.PromClient != nil {
		promCtx, cancel := context.WithTimeout(ctx, diagnosisPromTimeout)
		if f, err := cs.PromClient.GetDCGMCardMetrics(promCtx, diagnosisMetricWindow); err == nil {
			fleet = f
		} else {
			report.Notes = append(report.Notes, "dcgm: "+err.Error())
		}
		if inf, err := cs.PromClient.GetInferenceMetrics(promCtx, diagnosisMetricWindow); err == nil {
			inference = inf
		} else {
			report.Notes = append(report.Notes, "inference metrics: "+err.Error())
		}
		cancel()
	}
	candidates := selectLogCandidates(snap.gpuPods, report.Findings)
	samples, skipped := collectLogFingerprints(ctx, user, cs.Name, candidates, kubeLogFetcher(cs))
	mergeDiagnosisEnrichment(report, fleet, inference, samples, skipped, snap.gpuPods, snap.workloads)
	applyLogsCheckedFlags(report, samples, skipped, cs.Name, user)
	resortFindings(report)
}

// applyLogsCheckedFlags marks, on per-pod findings, whether logs were checked
// (true) or skipped because the user lacks pods/log in that namespace (false).
func applyLogsCheckedFlags(report *DiagnosisReport, samples []podLogSample, skippedForPermission int, clusterName string, user model.User) {
	checked := true
	skipped := false
	sampled := map[string]bool{}
	for _, sample := range samples {
		sampled[sample.Namespace+"/"+sample.Pod] = true
	}
	for i := range report.Findings {
		f := &report.Findings[i]
		if f.Namespace == "" || f.Pod == "" || f.LogsChecked != nil {
			continue
		}
		if sampled[f.Namespace+"/"+f.Pod] {
			f.LogsChecked = &checked
		} else if skippedForPermission > 0 && !rbac.CanAccess(user, string(common.Pods), string(common.VerbLog), clusterName, f.Namespace) {
			f.LogsChecked = &skipped
		}
	}
}

// resortFindings restores the severity-first ordering after enrichment appended
// findings, keeping the response shape stable.
func resortFindings(report *DiagnosisReport) {
	sort.SliceStable(report.Findings, func(i, j int) bool {
		if severityRank(report.Findings[i].Severity) != severityRank(report.Findings[j].Severity) {
			return severityRank(report.Findings[i].Severity) < severityRank(report.Findings[j].Severity)
		}
		if report.Findings[i].Node != report.Findings[j].Node {
			return report.Findings[i].Node < report.Findings[j].Node
		}
		if report.Findings[i].Code != report.Findings[j].Code {
			return report.Findings[i].Code < report.Findings[j].Code
		}
		return report.Findings[i].ID < report.Findings[j].ID
	})
}
