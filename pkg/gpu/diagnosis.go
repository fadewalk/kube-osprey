package gpu

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
)

// Fault diagnosis turns the raw signals KubeOsprey already reads — node
// conditions, device-plugin resources, scheduler messages, queue state, pod
// statuses and Kubernetes events — into evidence-backed findings. The viewer
// does not mutate anything; every finding carries the evidence it was derived
// from and a few next-step codes the UI localises.
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"

	CategoryNode       = "node"
	CategoryHardware   = "hardware"
	CategoryScheduling = "scheduling"
	CategoryWorkload   = "workload"

	maxDiagnosisFindings = 100
	maxFindingEvidence   = 6
)

type DiagnosisReport struct {
	Cluster     string           `json:"cluster,omitempty"`
	GeneratedAt time.Time        `json:"generatedAt"`
	Summary     DiagnosisSummary `json:"summary"`
	Findings    []Finding        `json:"findings"`
	Notes       []string         `json:"notes,omitempty"`
}

type DiagnosisSummary struct {
	Critical          int `json:"critical"`
	Warning           int `json:"warning"`
	Info              int `json:"info"`
	NodesAffected     int `json:"nodesAffected"`
	WorkloadsAffected int `json:"workloadsAffected"`
	Nodes             int `json:"nodes"`
	HealthyNodes      int `json:"healthyNodes"`
	TotalGPUs         int `json:"totalGpus"`
	FreeGPUs          int `json:"freeGpus"`
	PendingGPUJobs    int `json:"pendingGpuJobs"`
}

// Finding is one diagnosis item. Code is stable; Title/Summary are left to the
// UI so the API stays language-neutral. Subject fields name the node, pod or
// top-level workload the finding is about. The causal-engine fields after
// Actions are additive and omitempty, so consumers written against the older
// shape keep parsing every response.
type Finding struct {
	ID        string            `json:"id"`
	Severity  string            `json:"severity"`
	Category  string            `json:"category"`
	Code      string            `json:"code"`
	Node      string            `json:"node,omitempty"`
	Namespace string            `json:"namespace,omitempty"`
	Pod       string            `json:"pod,omitempty"`
	Workload  *WorkloadRef      `json:"workload,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Evidence  []FindingEvidence `json:"evidence,omitempty"`
	Actions   []string          `json:"actions,omitempty"`
	// RootCauseCategory groups findings by what actually broke
	// (hardware_fault, software_cuda_error, memory_exhaustion, ...).
	RootCauseCategory string `json:"rootCauseCategory,omitempty"`
	// Xids lists NVIDIA Xid error codes extracted from evidence.
	Xids []int `json:"xids,omitempty"`
	// Advice is one human-readable remediation sentence.
	Advice string `json:"advice,omitempty"`
	// Engine names the inference engine detected on the pod (vllm, sglang, tgi,
	// ollama) when one was recognised.
	Engine string `json:"engine,omitempty"`
	// LogsChecked reports whether pod-log fingerprints were consulted: true
	// when logs were pulled, false when the pull was skipped (e.g. the user has
	// no pods/log permission). Absent means logs were not applicable.
	LogsChecked *bool `json:"logsChecked,omitempty"`
	// Startup breaks down where a slow GPU pod spent its startup time.
	Startup *StartupBreakdown `json:"startup,omitempty"`
	// SuggestedPlan is a pre-filled remediation whose tool name and args are
	// directly submittable to POST /api/v1/change-plans.
	SuggestedPlan *SuggestedChangePlan `json:"suggestedPlan,omitempty"`
}

// FindingEvidence keeps the raw evidence in front of the operator: scheduler
// wording, condition messages and event text are never paraphrased away.
type FindingEvidence struct {
	Kind     string `json:"kind"`
	Ref      string `json:"ref"`
	Message  string `json:"message,omitempty"`
	Count    int32  `json:"count,omitempty"`
	LastSeen string `json:"lastSeen,omitempty"`
}

type diagnosisInput struct {
	nodes      []NodeGPU
	allNodes   []corev1.Node
	pods       []corev1.Pod
	events     []corev1.Event
	queued     []QueuedPod
	scheduling SchedulingReport
	workloads  map[string]*WorkloadRef
}

// GetDiagnosis returns the evidence-backed GPU fault triage for one cluster.
// The shared snapshot contributes only public K8s state; per-user enrichments
// (log fingerprints, inference/DCGM metrics) are merged into a fresh report per
// request and never written back into the shared cache, so findings derived
// from one user's log access cannot leak to another.
func (h *Handler) GetDiagnosis(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	user := c.MustGet("user").(model.User)
	report, err := BuildDiagnosisForUser(c.Request.Context(), cs, cs.Name, user, wantsRefresh(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, report)
}

// diagnosisReport derives the fault triage from the shared cluster snapshot,
// so a request — and the cross-cluster fleet — reads nodes, pods, events,
// queue and scheduling state exactly once.
func (s *clusterSnapshot) diagnosisReport() DiagnosisReport {
	report := DiagnosisReport{Cluster: s.cluster}
	if s.podsErr != nil {
		report.Notes = append(report.Notes, "pods: "+s.podsErr.Error())
	}
	if s.eventsErr != nil {
		report.Notes = append(report.Notes, "events: "+s.eventsErr.Error())
	}
	if s.queueErr != nil {
		report.Notes = append(report.Notes, "queue: "+s.queueErr.Error())
	}
	built := buildDiagnosis(diagnosisInput{
		nodes:      s.nodes,
		allNodes:   s.allNodes,
		pods:       s.gpuPods,
		events:     s.events,
		queued:     s.queued,
		scheduling: s.scheduling,
		workloads:  s.workloads,
	})
	report.GeneratedAt = s.generatedAt
	report.Summary = built.Summary
	report.Findings = built.Findings
	if len(built.Notes) > 0 {
		report.Notes = append(report.Notes, built.Notes...)
	}
	return report
}

func listAllNodes(ctx context.Context, cs *cluster.ClientSet) ([]corev1.Node, error) {
	var list corev1.NodeList
	if err := cs.K8sClient.List(ctx, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

func listEvents(ctx context.Context, cs *cluster.ClientSet) ([]corev1.Event, error) {
	var list corev1.EventList
	if err := cs.K8sClient.List(ctx, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

func filterGPUPods(pods []corev1.Pod) []corev1.Pod {
	out := make([]corev1.Pod, 0)
	for i := range pods {
		if podGPURequest(&pods[i]) > 0 {
			out = append(out, pods[i])
		}
	}
	return out
}

// podGPURequest sums a pod's accelerator limits across containers and init
// containers, including nvidia.com/mig-* slices.
func podGPURequest(pod *corev1.Pod) int {
	total := 0
	for j := range pod.Spec.Containers {
		total += acceleratorLimit(&pod.Spec.Containers[j])
	}
	for j := range pod.Spec.InitContainers {
		total += acceleratorLimit(&pod.Spec.InitContainers[j])
	}
	return total
}

func buildDiagnosis(in diagnosisInput) DiagnosisReport { //nolint:gocyclo // rule-by-rule fault triage is intentionally one pass
	report := DiagnosisReport{Findings: []Finding{}}
	findings := make([]Finding, 0)
	seenIDs := map[string]int{}

	add := func(f Finding) {
		if len(f.Evidence) > maxFindingEvidence {
			f.Evidence = f.Evidence[:maxFindingEvidence]
		}
		base := f.ID
		if base == "" {
			base = strings.Join([]string{f.Code, f.Node, f.Namespace, f.Pod, f.Reason}, "|")
		}
		seenIDs[base]++
		if seenIDs[base] > 1 {
			f.ID = fmt.Sprintf("%s#%d", base, seenIDs[base])
		} else {
			f.ID = base
		}
		findings = append(findings, f)
	}

	gpuNodes := make(map[string]bool, len(in.nodes))
	for i := range in.nodes {
		n := &in.nodes[i]
		gpuNodes[n.Name] = true
		report.Summary.Nodes++
		report.Summary.TotalGPUs += n.Allocatable
		report.Summary.FreeGPUs += n.Free

		if !n.Ready {
			add(Finding{
				Severity: SeverityCritical,
				Category: CategoryNode,
				Code:     "node_not_ready",
				Node:     n.Name,
				Reason:   "NotReady",
				Evidence: []FindingEvidence{{Kind: "node", Ref: n.Name, Message: "NodeReady=False"}},
				Actions:  []string{"check_kubelet", "review_node_events", "cordon_replace_node"},
			})
		}

		problemConditions := 0
		for _, hc := range n.Health {
			if !hc.Problem {
				continue
			}
			problemConditions++
			sev := conditionSeverity(hc)
			msg := strings.TrimSpace(strings.Join(nonEmpty(hc.Reason, hc.Message), ": "))
			add(Finding{
				Severity: sev,
				Category: CategoryHardware,
				Code:     "node_health_condition",
				Node:     n.Name,
				Reason:   hc.Type,
				Evidence: []FindingEvidence{{
					Kind:     "condition",
					Ref:      n.Name + "/" + hc.Type,
					Message:  msg,
					LastSeen: hc.LastTransitionTime,
				}},
				Actions: []string{"check_health_agent", "review_node_events", "drain_if_needed"},
			})
		}

		if n.Quarantined && problemConditions == 0 {
			evidence := []FindingEvidence{}
			if !n.Schedulable {
				evidence = append(evidence, FindingEvidence{Kind: "node", Ref: n.Name, Message: "spec.unschedulable=true"})
			}
			for _, taint := range n.Taints {
				if taint.Effect != string(corev1.TaintEffectNoSchedule) && taint.Effect != string(corev1.TaintEffectNoExecute) {
					continue
				}
				msg := taint.Key + ":" + taint.Effect
				if taint.Value != "" {
					msg = taint.Key + "=" + taint.Value + ":" + taint.Effect
				}
				evidence = append(evidence, FindingEvidence{Kind: "taint", Ref: n.Name, Message: msg})
			}
			add(Finding{
				Severity: SeverityWarning,
				Category: CategoryNode,
				Code:     "node_quarantined",
				Node:     n.Name,
				Reason:   "quarantined",
				Evidence: evidence,
				Actions:  []string{"confirm_quarantine_reason", "return_to_service_when_healthy"},
			})
		}

		if n.Capacity > 0 && n.Allocatable == 0 {
			add(Finding{
				Severity: SeverityCritical,
				Category: CategoryNode,
				Code:     "gpu_unavailable",
				Node:     n.Name,
				Reason:   "allocatable_zero",
				Evidence: []FindingEvidence{{
					Kind:    "node",
					Ref:     n.Name,
					Message: fmt.Sprintf("capacity=%d allocatable=0", n.Capacity),
				}},
				Actions: []string{"check_device_plugin", "check_driver", "review_node_events"},
			})
		}
	}

	// GPU-labelled nodes that advertise no accelerator resource at all almost
	// always mean the device plugin or driver never came up.
	for i := range in.allNodes {
		raw := &in.allNodes[i]
		if gpuNodes[raw.Name] || !hasGPULabel(raw) {
			continue
		}
		if _, _, ok := nodeGPUResource(raw); ok {
			continue
		}
		labels := []string{}
		for _, key := range []string{"nvidia.com/gpu.product", "nvidia.com/gpu.present", "amd.com/gpu.product"} {
			if value := raw.Labels[key]; value != "" {
				labels = append(labels, key+"="+value)
			}
		}
		sort.Strings(labels)
		add(Finding{
			Severity: SeverityWarning,
			Category: CategoryNode,
			Code:     "device_plugin_missing",
			Node:     raw.Name,
			Reason:   "no_gpu_resource",
			Evidence: []FindingEvidence{{Kind: "node", Ref: raw.Name, Message: strings.Join(labels, ", ")}},
			Actions:  []string{"install_device_plugin", "check_gpu_operator", "verify_node_labels"},
		})
	}

	addDriverMismatch(in.nodes, add)

	// Scheduler and queue state.
	addPendingWorkloads(in.queued, in.workloads, add)
	addPodFailures(in.pods, in.workloads, add)
	addHardwareEvents(in.nodes, in.pods, in.workloads, in.events, add)
	addSchedulingFindings(in.scheduling, add)

	// Causal engine: Xid fingerprints, CUDA OOM in termination messages and
	// startup-phase breakdowns from the same public K8s data. The engine tag
	// pass annotates existing findings with detected inference engines.
	addCausalFindings(in, add)
	tagInferenceEngines(findings, inferenceEngineMap(in.pods))

	sort.SliceStable(findings, func(i, j int) bool {
		if severityRank(findings[i].Severity) != severityRank(findings[j].Severity) {
			return severityRank(findings[i].Severity) < severityRank(findings[j].Severity)
		}
		if findings[i].Node != findings[j].Node {
			return findings[i].Node < findings[j].Node
		}
		if findings[i].Code != findings[j].Code {
			return findings[i].Code < findings[j].Code
		}
		return findings[i].ID < findings[j].ID
	})
	if len(findings) > maxDiagnosisFindings {
		report.Notes = append(report.Notes, fmt.Sprintf("findings truncated to %d", maxDiagnosisFindings))
		findings = findings[:maxDiagnosisFindings]
	}
	report.Findings = findings

	nodeAffected := map[string]bool{}
	workloadAffected := map[string]bool{}
	for i := range findings {
		f := &findings[i]
		if f.Severity != SeverityInfo {
			if f.Node != "" && gpuNodes[f.Node] {
				nodeAffected[f.Node] = true
			}
			if f.Workload != nil {
				workloadAffected[f.Workload.Namespace+"/"+f.Workload.Kind+"/"+f.Workload.Name] = true
			} else if f.Namespace != "" && f.Pod != "" {
				workloadAffected[f.Namespace+"/"+f.Pod] = true
			}
		}
		switch f.Severity {
		case SeverityCritical:
			report.Summary.Critical++
		case SeverityWarning:
			report.Summary.Warning++
		default:
			report.Summary.Info++
		}
	}
	report.Summary.NodesAffected = len(nodeAffected)
	report.Summary.WorkloadsAffected = len(workloadAffected)
	report.Summary.PendingGPUJobs = len(in.queued)
	if report.Summary.Nodes > report.Summary.NodesAffected {
		report.Summary.HealthyNodes = report.Summary.Nodes - report.Summary.NodesAffected
	}
	return report
}

func addDriverMismatch(nodes []NodeGPU, add func(Finding)) {
	versions := map[string][]string{}
	for i := range nodes {
		if nodes[i].DriverVersion == "" {
			continue
		}
		versions[nodes[i].DriverVersion] = append(versions[nodes[i].DriverVersion], nodes[i].Name)
	}
	if len(versions) <= 1 {
		return
	}
	keys := make([]string, 0, len(versions))
	for v := range versions {
		keys = append(keys, v)
	}
	sort.Strings(keys)
	evidence := make([]FindingEvidence, 0, len(keys))
	for _, version := range keys {
		names := versions[version]
		sort.Strings(names)
		if len(names) > 5 {
			names = append(names[:5], fmt.Sprintf("+%d more", len(versions[version])-5))
		}
		evidence = append(evidence, FindingEvidence{
			Kind:    "driver",
			Ref:     version,
			Message: fmt.Sprintf("%d node(s): %s", len(versions[version]), strings.Join(names, ", ")),
		})
	}
	add(Finding{
		Severity: SeverityWarning,
		Category: CategoryNode,
		Code:     "driver_mismatch",
		Reason:   fmt.Sprintf("%d versions", len(keys)),
		Evidence: evidence,
		Actions:  []string{"align_driver_version", "check_gpu_operator"},
	})
}

type pendingGroup struct {
	key   string
	items []QueuedPod
}

func addPendingWorkloads(queued []QueuedPod, workloads map[string]*WorkloadRef, add func(Finding)) {
	groups := map[string]*pendingGroup{}
	order := make([]string, 0)
	for _, q := range queued {
		workload := q.Workload
		if workload == nil {
			workload = workloads[q.Namespace+"/"+q.Pod]
		}
		key := "pod:" + q.Namespace + "/" + q.Pod
		if workload != nil {
			key = "workload:" + workload.Namespace + "/" + workload.Kind + "/" + workload.Name
		}
		group, ok := groups[key]
		if !ok {
			group = &pendingGroup{key: key}
			groups[key] = group
			order = append(order, key)
		}
		if workload != nil {
			q.Workload = workload
		}
		group.items = append(group.items, q)
	}
	sort.Strings(order)
	for _, key := range order {
		group := groups[key]
		primary := group.items[0]
		evidence := make([]FindingEvidence, 0, len(group.items))
		for _, q := range group.items {
			msg := q.Message
			if msg == "" && q.Hint != "" {
				msg = q.Hint
			}
			evidence = append(evidence, FindingEvidence{
				Kind:     "pod",
				Ref:      fmt.Sprintf("%s/%s (%d GPU)", q.Namespace, q.Pod, q.GPU),
				Message:  msg,
				LastSeen: q.Since,
			})
		}
		severity := SeverityWarning
		if primary.Reason == ReasonUnknown {
			severity = SeverityInfo
		}
		actions := actionsForQueueReason(primary.Reason)
		workload := primary.Workload
		if workload == nil {
			workload = workloads[primary.Namespace+"/"+primary.Pod]
		}
		finding := Finding{
			Severity:  severity,
			Category:  CategoryScheduling,
			Code:      "workload_pending",
			Namespace: primary.Namespace,
			Reason:    string(primary.Reason),
			Evidence:  evidence,
			Actions:   actions,
		}
		if workload != nil {
			finding.Workload = workload
		} else {
			finding.Pod = primary.Pod
		}
		add(finding)
	}
}

func actionsForQueueReason(reason QueueReason) []string {
	switch reason {
	case ReasonInsufficientGPU:
		return []string{"add_capacity", "release_idle_gpus", "check_quota"}
	case ReasonTaintMismatch:
		return []string{"check_node_taints", "review_scheduler_message"}
	case ReasonSelectorMismatch:
		return []string{"check_node_selector", "review_scheduler_message"}
	case ReasonUnschedulable:
		return []string{"check_cordoned_nodes", "review_scheduler_message"}
	default:
		return []string{"review_scheduler_message"}
	}
}

type podFailure struct {
	reason    string
	message   string
	container string
	restarts  int32
}

func addPodFailures(pods []corev1.Pod, workloads map[string]*WorkloadRef, add func(Finding)) {
	for i := range pods {
		pod := &pods[i]
		failures := podFailuresFor(pod)
		if len(failures) == 0 {
			continue
		}
		evidence := make([]FindingEvidence, 0, len(failures))
		actions := []string{"inspect_pod_logs", "inspect_events"}
		hasOOM := false
		hasGPUHint := false
		for _, failure := range failures {
			ref := pod.Namespace + "/" + pod.Name
			if failure.container != "" {
				ref += ":" + failure.container
			}
			evidence = append(evidence, FindingEvidence{
				Kind:    "container",
				Ref:     ref,
				Message: strings.TrimSpace(strings.Join(nonEmpty(failure.reason, failure.message), ": ")),
				Count:   failure.restarts,
			})
			if failure.reason == "OOMKilled" {
				hasOOM = true
			}
			if hasGPUFaultText(failure.message + " " + failure.reason) {
				hasGPUHint = true
			}
		}
		if hasOOM {
			actions = append(actions, "check_memory_limit")
		}
		if hasGPUHint {
			actions = append(actions, "check_gpu_health")
		}
		finding := Finding{
			Severity:  SeverityWarning,
			Category:  CategoryWorkload,
			Code:      "pod_failing",
			Namespace: pod.Namespace,
			Pod:       pod.Name,
			Reason:    failures[0].reason,
			Evidence:  evidence,
			Actions:   actions,
		}
		if workload := workloads[pod.Namespace+"/"+pod.Name]; workload != nil {
			finding.Workload = workload
		}
		add(finding)
	}
}

func podFailuresFor(pod *corev1.Pod) []podFailure {
	var failures []podFailure
	collect := func(statuses []corev1.ContainerStatus) {
		for i := range statuses {
			cs := &statuses[i]
			if waiting := cs.State.Waiting; waiting != nil && isFailureWaitingReason(waiting.Reason) {
				failures = append(failures, podFailure{
					reason:    waiting.Reason,
					message:   waiting.Message,
					container: cs.Name,
					restarts:  cs.RestartCount,
				})
			}
			if terminated := cs.LastTerminationState.Terminated; terminated != nil && isFailureTerminated(terminated) {
				failures = append(failures, podFailure{
					reason:    terminated.Reason,
					message:   terminated.Message,
					container: cs.Name,
					restarts:  cs.RestartCount,
				})
			}
		}
	}
	collect(pod.Status.InitContainerStatuses)
	collect(pod.Status.ContainerStatuses)
	if len(failures) == 0 && pod.Status.Phase == corev1.PodFailed {
		failures = append(failures, podFailure{reason: "Failed", message: pod.Status.Message})
	}
	return dedupePodFailures(failures)
}

func dedupePodFailures(failures []podFailure) []podFailure {
	out := make([]podFailure, 0, len(failures))
	seen := map[string]bool{}
	for _, failure := range failures {
		key := failure.container + "|" + failure.reason
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, failure)
	}
	return out
}

func isFailureWaitingReason(reason string) bool {
	switch reason {
	case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "CreateContainerError", "RunContainerError":
		return true
	}
	return false
}

func isFailureTerminated(terminated *corev1.ContainerStateTerminated) bool {
	if terminated.Reason == "Completed" || terminated.ExitCode == 0 {
		return false
	}
	switch terminated.Reason {
	case "OOMKilled", "Error", "ContainerCannotRun", "StartError":
		return true
	}
	return terminated.ExitCode != 0
}

var gpuFaultKeywords = []string{
	"xid", "ecc", "nvlink", "nvrm", "fallen off the bus", "gpu has fallen",
	"uncorrectable", "hardware error", "gpu error", "gpu failure", "device failure",
}

func hasGPUFaultText(text string) bool {
	lower := strings.ToLower(text)
	for _, keyword := range gpuFaultKeywords {
		if strings.Contains(lower, keyword) {
			return true
		}
	}
	return false
}

func addHardwareEvents(nodes []NodeGPU, pods []corev1.Pod, workloads map[string]*WorkloadRef, events []corev1.Event, add func(Finding)) {
	gpuNodes := make(map[string]bool, len(nodes))
	for i := range nodes {
		gpuNodes[nodes[i].Name] = true
	}
	gpuPods := make(map[string]bool, len(pods))
	for i := range pods {
		gpuPods[pods[i].Namespace+"/"+pods[i].Name] = true
	}

	type eventGroup struct {
		key       string
		kind      string
		namespace string
		name      string
		podKey    string
		reason    string
		message   string
		count     int32
		lastSeen  time.Time
	}
	groups := map[string]*eventGroup{}
	for i := range events {
		event := &events[i]
		if !hasGPUFaultText(event.Reason + " " + event.Message) {
			continue
		}
		kind := event.InvolvedObject.Kind
		namespace := event.InvolvedObject.Namespace
		name := event.InvolvedObject.Name
		switch kind {
		case "Node":
			if !gpuNodes[name] {
				continue
			}
		case "Pod":
			if !gpuPods[namespace+"/"+name] {
				continue
			}
		default:
			continue
		}
		key := kind + "|" + namespace + "|" + name + "|" + event.Reason
		group, ok := groups[key]
		if !ok {
			group = &eventGroup{
				key:       key,
				kind:      kind,
				namespace: namespace,
				name:      name,
				reason:    event.Reason,
				message:   event.Message,
			}
			if kind == "Pod" {
				group.podKey = namespace + "/" + name
			}
			groups[key] = group
		}
		count := event.Count
		if count <= 0 {
			count = 1
		}
		group.count += count
		if event.Message != "" {
			group.message = event.Message
		}
		seen := eventTime(event)
		if seen.After(group.lastSeen) {
			group.lastSeen = seen
		}
	}

	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		group := groups[key]
		severity := SeverityWarning
		if hasHardwareCriticalText(group.reason + " " + group.message) {
			severity = SeverityCritical
		}
		finding := Finding{
			Severity: severity,
			Category: CategoryHardware,
			Code:     "hardware_event",
			Reason:   strings.TrimSpace(group.reason),
			Evidence: []FindingEvidence{{
				Kind:     strings.ToLower(group.kind),
				Ref:      eventRef(group.kind, group.namespace, group.name),
				Message:  group.message,
				Count:    group.count,
				LastSeen: formatEventTime(group.lastSeen),
			}},
			Actions: []string{"review_node_health", "review_node_events", "open_vendor_diagnostics"},
		}
		if group.kind == "Node" {
			finding.Node = group.name
			if severity == SeverityCritical {
				finding.Actions = append(finding.Actions, "drain_if_needed")
			}
		} else {
			finding.Namespace = group.namespace
			finding.Pod = group.name
			if workload := workloads[group.podKey]; workload != nil {
				finding.Workload = workload
			}
		}
		add(finding)
	}
}

func hasHardwareCriticalText(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range []string{"xid", "ecc", "nvlink", "fallen off the bus", "uncorrectable", "hardware error"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func eventRef(kind, namespace, name string) string {
	if kind == "Node" {
		return name
	}
	if namespace != "" {
		return namespace + "/" + name
	}
	return name
}

func eventTime(event *corev1.Event) time.Time {
	if !event.LastTimestamp.IsZero() {
		return event.LastTimestamp.Time
	}
	if !event.EventTime.IsZero() {
		return event.EventTime.Time
	}
	return event.FirstTimestamp.Time
}

func formatEventTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func addSchedulingFindings(scheduling SchedulingReport, add func(Finding)) {
	if scheduling.Kueue != nil {
		for _, queue := range scheduling.Kueue.ClusterQueues {
			if !queue.Stopped {
				continue
			}
			add(Finding{
				Severity: SeverityWarning,
				Category: CategoryScheduling,
				Code:     "kueue_stopped",
				Reason:   "stopPolicy",
				Evidence: []FindingEvidence{{
					Kind:    "queue",
					Ref:     queue.Name,
					Message: fmt.Sprintf("pending=%d admitting=%d %s", queue.Pending, queue.Admitting, queue.Condition),
				}},
				Actions: []string{"check_cluster_queue_stop_policy", "review_queue_quota"},
			})
		}
		if len(scheduling.Kueue.Pending) > 0 {
			evidence := make([]FindingEvidence, 0, minInt(len(scheduling.Kueue.Pending), maxFindingEvidence))
			for _, pending := range scheduling.Kueue.Pending {
				if len(evidence) >= maxFindingEvidence {
					break
				}
				msg := strings.TrimSpace(strings.Join(nonEmpty(pending.Reason, pending.Message), ": "))
				ref := pending.Namespace + "/" + pending.Name
				if pending.ClusterQueue != "" {
					ref += " → " + pending.ClusterQueue
				}
				evidence = append(evidence, FindingEvidence{Kind: "queue", Ref: ref, Message: msg})
			}
			add(Finding{
				Severity: SeverityWarning,
				Category: CategoryScheduling,
				Code:     "kueue_pending",
				Reason:   fmt.Sprintf("%d pending", len(scheduling.Kueue.Pending)),
				Evidence: evidence,
				Actions:  []string{"check_queue_quota", "review_pending_workloads"},
			})
		}
	}
	if scheduling.Volcano != nil {
		var incomplete []PodGroupStatus
		for _, group := range scheduling.Volcano.PodGroups {
			if !group.Ready && group.MinMember > 0 {
				incomplete = append(incomplete, group)
			}
		}
		if len(incomplete) > 0 {
			evidence := make([]FindingEvidence, 0, minInt(len(incomplete), maxFindingEvidence))
			for _, group := range incomplete {
				if len(evidence) >= maxFindingEvidence {
					break
				}
				msg := fmt.Sprintf("running=%d minMember=%d phase=%s", group.Running, group.MinMember, group.Phase)
				if group.Queue != "" {
					msg += " queue=" + group.Queue
				}
				evidence = append(evidence, FindingEvidence{
					Kind:    "podgroup",
					Ref:     group.Namespace + "/" + group.Name,
					Message: msg,
				})
			}
			add(Finding{
				Severity: SeverityWarning,
				Category: CategoryScheduling,
				Code:     "volcano_gang_incomplete",
				Reason:   fmt.Sprintf("%d gangs", len(incomplete)),
				Evidence: evidence,
				Actions:  []string{"check_gang_members", "check_queue_quota", "review_scheduler_message"},
			})
		}
	}
}

func hasGPULabel(node *corev1.Node) bool {
	for _, key := range []string{"nvidia.com/gpu.product", "nvidia.com/gpu.present", "amd.com/gpu.product"} {
		if node.Labels[key] != "" {
			return true
		}
	}
	return false
}

func conditionSeverity(condition HealthCondition) string {
	text := strings.ToLower(condition.Type + " " + condition.Reason + " " + condition.Message)
	for _, marker := range []string{"xid", "ecc", "nvlink", "fallen", "fatal", "critical", "failed", "failure", "unhealthy", "error", "offline"} {
		if strings.Contains(text, marker) {
			return SeverityCritical
		}
	}
	if strings.Contains(strings.ToLower(condition.Type), "driver") && !strings.Contains(strings.ToLower(condition.Type), "ready") {
		return SeverityCritical
	}
	if strings.Contains(strings.ToLower(condition.Type), "driverready") && strings.EqualFold(condition.Status, "False") {
		return SeverityCritical
	}
	return SeverityWarning
}

func severityRank(severity string) int {
	switch severity {
	case SeverityCritical:
		return 0
	case SeverityWarning:
		return 1
	default:
		return 2
	}
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
