package gpu

import (
	"sort"
	"strconv"
	"strings"
)

// buildQueueReport groups pending pods by workload and aggregates blockers.
// It also stamps GroupKey back onto pods so the UI can expand a group without
// re-deriving the same grouping rules in TypeScript.
func buildQueueReport(pods []QueuedPod) QueueReport {
	if pods == nil {
		pods = []QueuedPod{}
	}
	report := QueueReport{
		Pods:      pods,
		Workloads: []QueuedWorkloadGroup{},
		Summary:   QueueSummary{ReasonCounts: map[string]int{}},
	}

	groups := map[string]*QueuedWorkloadGroup{}
	groupBlockers := map[string]map[string]*QueueBlocker{}
	order := make([]string, 0)

	for i := range pods {
		pod := &pods[i]
		key := queueWorkloadKey(*pod)
		pod.GroupKey = key
		group, ok := groups[key]
		if !ok {
			group = &QueuedWorkloadGroup{
				Key:           key,
				Namespace:     pod.Namespace,
				Workload:      pod.Workload,
				Since:         pod.Since,
				Age:           pod.Age,
				PrimaryReason: pod.Reason,
			}
			if pod.Workload == nil {
				group.Pod = pod.Pod
			}
			groups[key] = group
			groupBlockers[key] = map[string]*QueueBlocker{}
			order = append(order, key)
		} else if pod.Workload != nil && group.Workload == nil {
			group.Workload = pod.Workload
			group.Pod = ""
		}
		if pod.Since != "" && (group.Since == "" || pod.Since < group.Since) {
			group.Since = pod.Since
			group.Age = pod.Age
		}
		if queueReasonPriority(pod.Reason) > queueReasonPriority(group.PrimaryReason) {
			group.PrimaryReason = pod.Reason
		}
		group.PodCount++
		group.GPUs += pod.GPU

		report.Summary.PendingPods++
		report.Summary.RequestedGPUs += pod.GPU
		report.Summary.ReasonCounts[string(pod.Reason)]++

		blockers := pod.Blockers
		if len(blockers) == 0 && pod.Reason != "" {
			blockers = []QueueBlocker{{Reason: pod.Reason, Detail: pod.Message}}
		}
		for _, blocker := range blockers {
			bkey := strings.Join([]string{string(blocker.Reason), blocker.Resource, blocker.Detail}, "|")
			aggregated, exists := groupBlockers[key][bkey]
			if !exists {
				copy := blocker
				copy.Pods = 0
				copy.Count = 0
				aggregated = &copy
				groupBlockers[key][bkey] = aggregated
			}
			aggregated.Pods++
			// Nodes overlap across pods of the same workload; keep the largest
			// node count instead of summing it into an impossible total.
			if blocker.Count > aggregated.Count {
				aggregated.Count = blocker.Count
			}
		}
	}

	report.Summary.PendingWorkloads = len(order)
	for _, key := range order {
		group := groups[key]
		blockers := make([]QueueBlocker, 0, len(groupBlockers[key]))
		for _, blocker := range groupBlockers[key] {
			blockers = append(blockers, *blocker)
		}
		sort.Slice(blockers, func(i, j int) bool {
			pi, pj := queueReasonPriority(blockers[i].Reason), queueReasonPriority(blockers[j].Reason)
			if pi != pj {
				return pi > pj
			}
			if blockers[i].Resource != blockers[j].Resource {
				return blockers[i].Resource < blockers[j].Resource
			}
			return blockers[i].Detail < blockers[j].Detail
		})
		if len(blockers) > 0 {
			group.Blockers = blockers
		}
		report.Workloads = append(report.Workloads, *group)
	}
	sort.Slice(report.Workloads, func(i, j int) bool {
		a, b := report.Workloads[i], report.Workloads[j]
		if a.Since != b.Since {
			if a.Since == "" {
				return false
			}
			if b.Since == "" {
				return true
			}
			return a.Since < b.Since
		}
		return a.Key < b.Key
	})
	if len(report.Summary.ReasonCounts) == 0 {
		report.Summary.ReasonCounts = nil
	}
	return report
}

func queueWorkloadKey(pod QueuedPod) string {
	if pod.Workload != nil {
		namespace := pod.Workload.Namespace
		if namespace == "" {
			namespace = pod.Namespace
		}
		return "workload:" + namespace + "/" + pod.Workload.Kind + "/" + pod.Workload.Name
	}
	return "pod:" + pod.Namespace + "/" + pod.Pod
}

func queueReasonPriority(reason QueueReason) int {
	switch reason {
	case ReasonQuotaExceeded:
		return 100
	case ReasonInsufficientGPU:
		return 90
	case ReasonInsufficientCPU, ReasonInsufficientMemory:
		return 80
	case ReasonInsufficientOther:
		return 70
	case ReasonTaintMismatch:
		return 60
	case ReasonSelectorMismatch:
		return 50
	case ReasonUnschedulable:
		return 40
	case ReasonPodAffinity:
		return 30
	case ReasonVolumeAffinity:
		return 20
	default:
		return 0
	}
}

// parseQueueBlockers turns the kube-scheduler's "0/N nodes are available: ..."
// sentence into one blocker per failed predicate. It deliberately keeps the
// original clause in Detail; the typed fields are only for grouping and
// localised labels.
func parseQueueBlockers(message string) []QueueBlocker {
	raw := strings.TrimSpace(message)
	if raw == "" {
		return nil
	}
	lowerRaw := strings.ToLower(raw)
	if strings.Contains(lowerRaw, "exceeded quota") || strings.Contains(lowerRaw, "quota exceeded") {
		return []QueueBlocker{{Reason: ReasonQuotaExceeded, Detail: raw}}
	}

	main := raw
	if idx := strings.Index(strings.ToLower(main), "preemption:"); idx >= 0 {
		main = main[:idx]
	}
	main = strings.TrimSpace(strings.TrimRight(main, ",.; "))
	if idx := strings.Index(main, "nodes are available:"); idx >= 0 {
		main = main[idx+len("nodes are available:"):]
	}
	main = strings.TrimSpace(strings.TrimRight(main, ":.,; "))

	segments := splitPredicateSegments(main)
	blockers := make([]QueueBlocker, 0, len(segments))
	seen := map[string]bool{}
	unparsed := make([]string, 0)
	for _, segment := range segments {
		segment = strings.TrimSpace(strings.Trim(segment, ".,;"))
		if segment == "" {
			continue
		}
		blocker, ok := parseQueueBlockerSegment(segment)
		if !ok {
			unparsed = append(unparsed, segment)
			continue
		}
		key := string(blocker.Reason) + "|" + blocker.Resource + "|" + blocker.Detail
		if seen[key] {
			continue
		}
		seen[key] = true
		blockers = append(blockers, blocker)
	}
	if len(blockers) == 0 && len(unparsed) > 0 {
		blockers = append(blockers, QueueBlocker{
			Reason: ReasonUnknown,
			Detail: strings.Join(unparsed, ", "),
		})
	}
	return blockers
}

func parseQueueBlockerSegment(segment string) (QueueBlocker, bool) {
	count := 0
	rest := segment
	fields := strings.Fields(segment)
	if len(fields) >= 2 {
		if parsed, err := strconv.Atoi(strings.TrimSuffix(fields[0], ",")); err == nil {
			count = parsed
			rest = strings.TrimSpace(strings.TrimPrefix(segment, fields[0]))
		}
	}
	lower := strings.ToLower(rest)
	blocker := QueueBlocker{Count: count, Detail: segment}

	switch {
	case strings.Contains(lower, "insufficient"):
		resource := strings.TrimSpace(rest[strings.Index(lower, "insufficient")+len("insufficient"):])
		resource = strings.Trim(resource, ".,; ")
		blocker.Resource = resource
		resourceLower := strings.ToLower(resource)
		switch {
		case strings.Contains(resourceLower, "gpu") || strings.Contains(resourceLower, "nvidia") || strings.Contains(resourceLower, "amd"):
			blocker.Reason = ReasonInsufficientGPU
		case resourceLower == "cpu":
			blocker.Reason = ReasonInsufficientCPU
		case strings.Contains(resourceLower, "memory"):
			blocker.Reason = ReasonInsufficientMemory
		default:
			blocker.Reason = ReasonInsufficientOther
		}
		return blocker, true
	case strings.Contains(lower, "untolerated taint") || strings.Contains(lower, "had taint") || strings.Contains(lower, "taint"):
		blocker.Reason = ReasonTaintMismatch
		return blocker, true
	case strings.Contains(lower, "volume") && strings.Contains(lower, "affinity"):
		blocker.Reason = ReasonVolumeAffinity
		return blocker, true
	case strings.Contains(lower, "didn't match") || strings.Contains(lower, "node affinity") || strings.Contains(lower, "nodeselector") || strings.Contains(lower, "node selector"):
		blocker.Reason = ReasonSelectorMismatch
		return blocker, true
	case strings.Contains(lower, "unschedulable") || strings.Contains(lower, "cordoned"):
		blocker.Reason = ReasonUnschedulable
		return blocker, true
	case strings.Contains(lower, "anti-affinity") || strings.Contains(lower, "pod affinity") || strings.Contains(lower, "affinity"):
		blocker.Reason = ReasonPodAffinity
		return blocker, true
	default:
		return QueueBlocker{}, false
	}
}

// splitPredicateSegments splits on commas that are not inside braces, brackets
// or parentheses, so taint and topology details stay intact.
func splitPredicateSegments(input string) []string {
	segments := make([]string, 0, 4)
	depth := 0
	start := 0
	for i, r := range input {
		switch r {
		case '{', '[', '(':
			depth++
		case '}', ']', ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				segments = append(segments, input[start:i])
				start = i + 1
			}
		}
	}
	if start < len(input) {
		segments = append(segments, input[start:])
	}
	return segments
}
