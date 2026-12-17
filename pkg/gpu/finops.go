package gpu

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
)

// FinOps thresholds for multi-GPU skew: a pod holding several cards is skewed
// when at least one card is busy above skewBusyUtilPct while another idles at or
// below skewIdleUtilPct for the whole window.
const (
	defaultFinOpsWindow = "1h"
	finOpsPromTimeout   = 10 * time.Second
	skewBusyUtilPct     = 50.0
	skewIdleUtilPct     = 10.0
)

// finOpsWindows mirrors the whitelist the Prometheus client enforces before any
// token is interpolated into PromQL.
var finOpsWindows = map[string]bool{
	"5m": true, "15m": true, "30m": true, "1h": true, "3h": true,
	"6h": true, "12h": true, "24h": true, "2d": true, "7d": true,
}

// FinOpsReport answers "where did the GPU budget go, and how much of it is
// being wasted?" The static allocation section is derived from Kubernetes state
// alone and is always populated; everything DCGM-dependent degrades gracefully
// to DCGMAvailable=false with a DegradedReason instead of an error.
type FinOpsReport struct {
	Cluster          string    `json:"cluster,omitempty"`
	GeneratedAt      time.Time `json:"generatedAt"`
	Window           string    `json:"window"`
	UtilThresholdPct float64   `json:"utilThresholdPct"`

	// Static allocation (always available).
	Summary    FinOpsSummary            `json:"summary"`
	Namespaces []NamespaceGPUAllocation `json:"namespaces"`

	// DCGM-backed sections (best effort).
	DCGMAvailable     bool                                `json:"dcgmAvailable"`
	DegradedReason    string                              `json:"degradedReason,omitempty"`
	WasteCandidates   []prometheus.GPUWasteCandidate      `json:"wasteCandidates"`
	SkewPods          []GPUSkewPod                        `json:"skewPods"`
	InferenceServices []prometheus.InferenceServiceMetric `json:"inferenceServices"`

	Notes []string `json:"notes,omitempty"`
}

// FinOpsSummary rolls the report up for the page header.
type FinOpsSummary struct {
	TotalAllocatable int     `json:"totalAllocatable"`
	TotalRequested   int     `json:"totalRequested"`
	RequestedPct     float64 `json:"requestedPct"`
	// Idle/Zombie/Skew counts are zero when DCGM is unavailable.
	IdleCandidateGPUs int `json:"idleCandidateGpus"`
	ZombieAllocGPUs   int `json:"zombieAllocGpus"`
	SkewPods          int `json:"skewPods"`
}

// NamespaceGPUAllocation is one namespace's static GPU footprint: how many
// cards its pods request, on which nodes and card models, and what share of the
// cluster's allocatable cards that represents.
type NamespaceGPUAllocation struct {
	Namespace     string   `json:"namespace"`
	RequestedGPUs int      `json:"requestedGpus"`
	Pods          int      `json:"pods"`
	SharePct      float64  `json:"sharePct"`
	Nodes         []string `json:"nodes,omitempty"`
	Models        []string `json:"models,omitempty"`
}

// GPUSkewPod is a pod that asked for several cards but only drives some of
// them, per DCGM window averages.
type GPUSkewPod struct {
	Namespace     string       `json:"namespace"`
	Pod           string       `json:"pod"`
	Node          string       `json:"node,omitempty"`
	RequestedGPUs int          `json:"requestedGpus"`
	CardUtilsAvg  []float64    `json:"cardUtilsAvg"`
	BusyCards     int          `json:"busyCards"`
	IdleCards     int          `json:"idleCards"`
	Detail        string       `json:"detail,omitempty"`
	Workload      *WorkloadRef `json:"workload,omitempty"`
}

// GetFinOps serves GET /gpu/finops. Prometheus absence or empty DCGM series
// degrade the report, never fail it.
func (h *Handler) GetFinOps(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	window, threshold, ok := parseFinOpsParams(c)
	if !ok {
		return
	}
	report, err := BuildFinOps(c.Request.Context(), cs, cs.Name, window, threshold, wantsRefresh(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, report)
}

// markPromUnavailable flips the report into degraded mode while keeping every
// static field populated.
func (r *FinOpsReport) markPromUnavailable(reason string) {
	r.DCGMAvailable = false
	r.DegradedReason = reason
	if r.WasteCandidates == nil {
		r.WasteCandidates = []prometheus.GPUWasteCandidate{}
	}
}

// mergeProm folds best-effort Prometheus results (and their errors) into the
// report. Any failure degrades the DCGM section instead of failing the response.
func (r *FinOpsReport) mergeProm(
	fleet *prometheus.GPUFleetMetrics, fleetErr error,
	waste *prometheus.GPUWasteReport, wasteErr error,
	inference *prometheus.InferenceMetrics, inferenceErr error,
) {
	if fleetErr != nil {
		r.DegradedReason = "DCGM metrics query failed"
		r.Notes = append(r.Notes, "dcgm: "+fleetErr.Error())
	} else {
		r.mergeDCGM(fleet)
	}
	if wasteErr != nil {
		r.Notes = append(r.Notes, "idle candidates: "+wasteErr.Error())
	} else {
		r.mergeWaste(waste)
	}
	if inferenceErr != nil {
		r.Notes = append(r.Notes, "inference metrics: "+inferenceErr.Error())
	} else {
		r.mergeInference(inference)
	}
	if !r.DCGMAvailable && r.DegradedReason == "" {
		reason := "no DCGM series found in Prometheus"
		if fleet != nil && len(fleet.Warnings) > 0 {
			reason = "DCGM exporter unreachable: " + fleet.Warnings[0]
		}
		r.DegradedReason = reason
	}
}

// parseFinOpsParams validates ?window= and ?utilThreshold=. An unsupported
// window is rejected (400) rather than interpolated; the threshold is clamped
// to [0,100].
func parseFinOpsParams(c *gin.Context) (window string, threshold float64, ok bool) {
	window = c.Query("window")
	if window == "" {
		window = defaultFinOpsWindow
	}
	if !finOpsWindows[window] {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
			"unsupported window %q: must be one of 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 7d", window)})
		return "", 0, false
	}
	threshold = 15.0
	if raw := c.Query("utilThreshold"); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || parsed < 0 || parsed > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "utilThreshold must be a number between 0 and 100"})
			return "", 0, false
		}
		threshold = parsed
	}
	return window, threshold, true
}

// buildFinOpsStatic aggregates namespace-level GPU allocation from Kubernetes
// state only: node allocatable, pod GPU limits, node placement and card models.
func buildFinOpsStatic(clusterName string, nodes []NodeGPU, pods []corev1.Pod, now time.Time, window string, threshold float64) *FinOpsReport {
	report := &FinOpsReport{
		Cluster:           clusterName,
		GeneratedAt:       now,
		Window:            window,
		UtilThresholdPct:  threshold,
		Namespaces:        []NamespaceGPUAllocation{},
		WasteCandidates:   []prometheus.GPUWasteCandidate{},
		SkewPods:          []GPUSkewPod{},
		InferenceServices: []prometheus.InferenceServiceMetric{},
	}

	modelByNode := make(map[string]string, len(nodes))
	for i := range nodes {
		n := &nodes[i]
		report.Summary.TotalAllocatable += n.Allocatable
		if n.Model != "" {
			modelByNode[n.Name] = n.Model
		}
	}

	type nsAlloc struct {
		entry NamespaceGPUAllocation
		nodes map[string]bool
		model map[string]bool
	}
	byNS := map[string]*nsAlloc{}
	for i := range pods {
		pod := &pods[i]
		if pod.Spec.NodeName == "" {
			continue // unscheduled: nothing allocated yet, the queue covers it
		}
		requested := podRequestedGPUs(pod)
		if requested <= 0 {
			continue
		}
		alloc, ok := byNS[pod.Namespace]
		if !ok {
			alloc = &nsAlloc{
				entry: NamespaceGPUAllocation{Namespace: pod.Namespace},
				nodes: map[string]bool{},
				model: map[string]bool{},
			}
			byNS[pod.Namespace] = alloc
		}
		alloc.entry.RequestedGPUs += requested
		alloc.entry.Pods++
		alloc.nodes[pod.Spec.NodeName] = true
		if m := modelByNode[pod.Spec.NodeName]; m != "" {
			alloc.model[m] = true
		}
	}

	for _, alloc := range byNS {
		entry := &alloc.entry
		entry.Nodes = sortedKeys(alloc.nodes)
		entry.Models = sortedKeys(alloc.model)
		if report.Summary.TotalAllocatable > 0 {
			entry.SharePct = round1(float64(entry.RequestedGPUs) / float64(report.Summary.TotalAllocatable) * 100)
		}
		report.Summary.TotalRequested += entry.RequestedGPUs
		report.Namespaces = append(report.Namespaces, *entry)
	}
	sort.Slice(report.Namespaces, func(i, j int) bool {
		if report.Namespaces[i].RequestedGPUs != report.Namespaces[j].RequestedGPUs {
			return report.Namespaces[i].RequestedGPUs > report.Namespaces[j].RequestedGPUs
		}
		return report.Namespaces[i].Namespace < report.Namespaces[j].Namespace
	})
	if report.Summary.TotalAllocatable > 0 {
		report.Summary.RequestedPct = round1(float64(report.Summary.TotalRequested) / float64(report.Summary.TotalAllocatable) * 100)
	}
	return report
}

// podRequestedGPUs sums container-level accelerator limits, including
// nvidia.com/mig-* slices. Init containers run sequentially with the main
// containers, so counting both would double-book the same cards.
func podRequestedGPUs(pod *corev1.Pod) int {
	total := 0
	for j := range pod.Spec.Containers {
		total += acceleratorLimit(&pod.Spec.Containers[j])
	}
	return total
}

// mergeDCGM folds the DCGM fleet snapshot into the report.
func (r *FinOpsReport) mergeDCGM(fleet *prometheus.GPUFleetMetrics) {
	if fleet == nil {
		return
	}
	r.DCGMAvailable = fleet.Available
	for _, warning := range fleet.Warnings {
		r.Notes = append(r.Notes, "dcgm: "+warning)
	}
}

// mergeWaste folds idle/zombie candidates in and updates the summary counts.
func (r *FinOpsReport) mergeWaste(waste *prometheus.GPUWasteReport) {
	if waste == nil {
		return
	}
	r.WasteCandidates = append(r.WasteCandidates, waste.Candidates...)
	for _, candidate := range waste.Candidates {
		switch candidate.Reason {
		case prometheus.GPUWasteReasonZombieAlloc:
			r.Summary.ZombieAllocGPUs++
		case prometheus.GPUWasteReasonFullyIdle:
			r.Summary.IdleCandidateGPUs++
		}
	}
}

// mergeInference folds serving metrics into the report.
func (r *FinOpsReport) mergeInference(inference *prometheus.InferenceMetrics) {
	if inference == nil {
		return
	}
	r.InferenceServices = append(r.InferenceServices, inference.Services...)
}

// mergeSkew detects multi-GPU pods driving only some of their cards. Cards are
// grouped per pod via the DCGM pod label; a pod qualifies when it requested at
// least two cards, at least two report window utilization, and the spread says
// some cards work while others sit idle.
func (r *FinOpsReport) mergeSkew(cards []prometheus.GPUDCGMCardMetric, pods []corev1.Pod, workloads map[string]*WorkloadRef) {
	requestedByPod := map[string]int{}
	podNames := map[string]corev1.Pod{}
	for i := range pods {
		pod := &pods[i]
		requestedByPod[pod.Namespace+"/"+pod.Name] = podRequestedGPUs(pod)
		podNames[pod.Name] = *pod
	}

	byPod := map[string][]prometheus.GPUDCGMCardMetric{}
	order := []string{}
	for i := range cards {
		card := &cards[i]
		if card.Pod == "" {
			continue // cannot attribute utilization to a pod honestly
		}
		namespace := card.Namespace
		if namespace == "" {
			if pod, ok := podNames[card.Pod]; ok {
				namespace = pod.Namespace
			}
		}
		key := namespace + "/" + card.Pod
		if _, seen := byPod[key]; !seen {
			order = append(order, key)
		}
		byPod[key] = append(byPod[key], *card)
	}
	sort.Strings(order)

	for _, key := range order {
		cardList := byPod[key]
		requested := requestedByPod[key]
		if requested < 2 {
			continue
		}
		var utils []float64
		node := ""
		busy, idle := 0, 0
		maxBusy, maxIdle := 0.0, 0.0
		for _, card := range cardList {
			if !card.HasUtilAvg {
				continue
			}
			utils = append(utils, round1(card.UtilAvg))
			if card.Node != "" && node == "" {
				node = card.Node
			}
			if card.UtilAvg > skewBusyUtilPct {
				busy++
				if card.UtilAvg > maxBusy {
					maxBusy = card.UtilAvg
				}
			} else if card.UtilAvg <= skewIdleUtilPct {
				idle++
				if card.UtilAvg > maxIdle {
					maxIdle = card.UtilAvg
				}
			}
		}
		if busy < 1 || idle < 1 || len(utils) < 2 {
			continue
		}
		skew := GPUSkewPod{
			Namespace:     cardList[0].Namespace,
			Pod:           cardList[0].Pod,
			Node:          node,
			RequestedGPUs: requested,
			CardUtilsAvg:  utils,
			BusyCards:     busy,
			IdleCards:     idle,
			Detail: fmt.Sprintf("%d of %d requested cards idle (avg util <= %.0f%%) while %d card(s) run above %.0f%%",
				idle, requested, skewIdleUtilPct, busy, skewBusyUtilPct),
			Workload: workloads[key],
		}
		r.SkewPods = append(r.SkewPods, skew)
	}
	r.Summary.SkewPods = len(r.SkewPods)
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
