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
	// CostEnabled reports whether the money estimates are part of this report.
	// When false every cost field is zeroed with Currency empty, release plans
	// describe cards and utilization only, and CSV exports drop the pricing
	// columns. Card counts and utilization stay populated either way.
	CostEnabled bool `json:"costEnabled"`

	// Static allocation (always available).
	Summary    FinOpsSummary            `json:"summary"`
	Namespaces []NamespaceGPUAllocation `json:"namespaces"`
	Teams      []TeamGPUAllocation      `json:"teams"`

	// DCGM-backed sections (best effort).
	DCGMAvailable     bool                                `json:"dcgmAvailable"`
	DegradedReason    string                              `json:"degradedReason,omitempty"`
	WasteCandidates   []FinOpsWasteItem                   `json:"wasteCandidates"`
	SkewPods          []GPUSkewPod                        `json:"skewPods"`
	InferenceServices []prometheus.InferenceServiceMetric `json:"inferenceServices"`

	Notes []string `json:"notes,omitempty"`

	// teamByPod maps "namespace/pod" to the owning team; it powers waste
	// attribution in mergeWaste and never serializes.
	teamByPod map[string]string
}

// FinOpsWasteItem embeds the prometheus waste candidate so its JSON flattens
// to exactly the legacy shape (card/reason/detail/recommendation) plus the
// commercial add-ons, keeping old consumers parsing untouched.
type FinOpsWasteItem struct {
	prometheus.GPUWasteCandidate
	// EstimatedMonthlyWaste is the reference-rate cost of holding this card
	// idle for one month (730h).
	EstimatedMonthlyWaste float64              `json:"estimatedMonthlyWaste"`
	SuggestedPlan         *SuggestedChangePlan `json:"suggestedPlan,omitempty"`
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

	// Estimated costs from reference (or overridden) hourly rates.
	Currency string `json:"currency"`
	// HourlyRate is the user-supplied single-card rate override; 0 means the
	// estimate mixes per-model reference rates.
	HourlyRate                 float64 `json:"hourlyRate"`
	EstimatedHourlyCost        float64 `json:"estimatedHourlyCost"`
	EstimatedMonthlyCost       float64 `json:"estimatedMonthlyCost"`
	EstimatedWastedMonthlyCost float64 `json:"estimatedWastedMonthlyCost"`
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
	// Estimated costs from reference (or overridden) hourly rates.
	EstimatedHourlyCost  float64 `json:"estimatedHourlyCost"`
	EstimatedMonthlyCost float64 `json:"estimatedMonthlyCost"`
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
	// EstimatedMonthlyWaste prices the idle cards of this pod for one month.
	EstimatedMonthlyWaste float64 `json:"estimatedMonthlyWaste"`
}

// GetFinOps serves GET /gpu/finops. Prometheus absence or empty DCGM series
// degrade the report, never fail it. Optional ?currency= (USD default, CNY)
// and ?hourlyRate= (single-card rate override; 0 or omitted mixes per-model
// reference rates) steer the cost estimates.
func (h *Handler) GetFinOps(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	window, threshold, currency, hourlyRate, ok := parseFinOpsParams(c)
	if !ok {
		return
	}
	report, err := BuildFinOpsWithOptions(c.Request.Context(), cs, cs.Name, FinOpsOptions{
		Window:        window,
		UtilThreshold: threshold,
		Currency:      currency,
		HourlyRate:    hourlyRate,
		Refresh:       wantsRefresh(c),
	})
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
		r.WasteCandidates = []FinOpsWasteItem{}
	}
}

// stripCosts removes every money estimate from the report while keeping the
// structure (and the card counts / utilization signals) intact. Waste and skew
// sections merge afterwards and stay money-free because rateForCard respects
// CostEnabled.
func (r *FinOpsReport) stripCosts() {
	r.Summary.Currency = ""
	r.Summary.HourlyRate = 0
	r.Summary.EstimatedHourlyCost = 0
	r.Summary.EstimatedMonthlyCost = 0
	r.Summary.EstimatedWastedMonthlyCost = 0
	for i := range r.Namespaces {
		r.Namespaces[i].EstimatedHourlyCost = 0
		r.Namespaces[i].EstimatedMonthlyCost = 0
	}
	for i := range r.Teams {
		r.Teams[i].EstimatedHourlyCost = 0
		r.Teams[i].EstimatedMonthlyCost = 0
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

// parseFinOpsParams validates ?window=, ?utilThreshold=?, ?currency= and
// ?hourlyRate=. An unsupported window is rejected (400) rather than
// interpolated; the threshold is clamped to [0,100]; the currency must be USD
// (default) or CNY; the rate override must be a non-negative number.
func parseFinOpsParams(c *gin.Context) (window string, threshold float64, currency string, hourlyRate float64, ok bool) {
	window = c.Query("window")
	if window == "" {
		window = defaultFinOpsWindow
	}
	if !finOpsWindows[window] {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
			"unsupported window %q: must be one of 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 7d", window)})
		return "", 0, "", 0, false
	}
	threshold = 15.0
	if raw := c.Query("utilThreshold"); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || parsed < 0 || parsed > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "utilThreshold must be a number between 0 and 100"})
			return "", 0, "", 0, false
		}
		threshold = parsed
	}
	currency, valid := normalizeFinOpsCurrency(c.Query("currency"))
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "currency must be USD or CNY"})
		return "", 0, "", 0, false
	}
	if raw := c.Query("hourlyRate"); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil || !validHourlyRate(parsed) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "hourlyRate must be a non-negative number"})
			return "", 0, "", 0, false
		}
		hourlyRate = parsed
	}
	return window, threshold, currency, hourlyRate, true
}

// buildFinOpsStatic aggregates namespace- and team-level GPU allocation from
// Kubernetes state only: node allocatable, pod GPU limits, node placement,
// card models and reference-rate cost estimates. currency must already be
// normalized; hourlyRate <= 0 selects per-model reference rates. The report
// comes out CostEnabled=true; BuildFinOpsWithOptions strips the estimates when
// the cost display toggle is off.
func buildFinOpsStatic(clusterName string, nodes []NodeGPU, pods []corev1.Pod, now time.Time, window string, threshold float64, currency string, hourlyRate float64) *FinOpsReport {
	report := &FinOpsReport{
		Cluster:           clusterName,
		GeneratedAt:       now,
		Window:            window,
		UtilThresholdPct:  threshold,
		CostEnabled:       true,
		Namespaces:        []NamespaceGPUAllocation{},
		Teams:             []TeamGPUAllocation{},
		WasteCandidates:   []FinOpsWasteItem{},
		SkewPods:          []GPUSkewPod{},
		InferenceServices: []prometheus.InferenceServiceMetric{},
		teamByPod:         map[string]string{},
	}
	report.Summary.Currency = currency
	report.Summary.HourlyRate = hourlyRate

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
	type teamAlloc struct {
		entry      TeamGPUAllocation
		namespaces map[string]bool
	}
	byTeam := map[string]*teamAlloc{}
	teamOf := func(pod *corev1.Pod) *teamAlloc {
		team := teamOfPod(pod)
		alloc, ok := byTeam[team]
		if !ok {
			alloc = &teamAlloc{
				entry:      TeamGPUAllocation{Team: team},
				namespaces: map[string]bool{},
			}
			byTeam[team] = alloc
		}
		return alloc
	}
	// rateOf prices the cards a pod holds: the override when set, otherwise
	// the model of the node it landed on (unknown model → default rate).
	rateOf := func(nodeName string) float64 {
		if hourlyRate > 0 {
			return hourlyRate
		}
		return modelHourlyRate(modelByNode[nodeName], currency)
	}

	for i := range pods {
		pod := &pods[i]
		if pod.Spec.NodeName == "" {
			continue // unscheduled: nothing allocated yet, the queue covers it
		}
		requested := podRequestedGPUs(pod)
		if requested <= 0 {
			continue
		}
		podCost := float64(requested) * rateOf(pod.Spec.NodeName)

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
		alloc.entry.EstimatedHourlyCost = round2(alloc.entry.EstimatedHourlyCost + podCost)
		alloc.nodes[pod.Spec.NodeName] = true
		if m := modelByNode[pod.Spec.NodeName]; m != "" {
			alloc.model[m] = true
		}

		team := teamOf(pod)
		team.entry.RequestedGPUs += requested
		team.entry.Pods++
		team.entry.EstimatedHourlyCost = round2(team.entry.EstimatedHourlyCost + podCost)
		team.namespaces[pod.Namespace] = true
		report.teamByPod[pod.Namespace+"/"+pod.Name] = team.entry.Team
	}

	for _, alloc := range byNS {
		entry := &alloc.entry
		entry.Nodes = sortedKeys(alloc.nodes)
		entry.Models = sortedKeys(alloc.model)
		entry.EstimatedMonthlyCost = round2(entry.EstimatedHourlyCost * hoursPerMonth)
		if report.Summary.TotalAllocatable > 0 {
			entry.SharePct = round1(float64(entry.RequestedGPUs) / float64(report.Summary.TotalAllocatable) * 100)
		}
		report.Summary.TotalRequested += entry.RequestedGPUs
		report.Summary.EstimatedHourlyCost = round2(report.Summary.EstimatedHourlyCost + entry.EstimatedHourlyCost)
		report.Namespaces = append(report.Namespaces, *entry)
	}
	sort.Slice(report.Namespaces, func(i, j int) bool {
		if report.Namespaces[i].RequestedGPUs != report.Namespaces[j].RequestedGPUs {
			return report.Namespaces[i].RequestedGPUs > report.Namespaces[j].RequestedGPUs
		}
		return report.Namespaces[i].Namespace < report.Namespaces[j].Namespace
	})

	for _, alloc := range byTeam {
		entry := &alloc.entry
		entry.Namespaces = sortedKeys(alloc.namespaces)
		entry.EstimatedMonthlyCost = round2(entry.EstimatedHourlyCost * hoursPerMonth)
		if report.Summary.TotalAllocatable > 0 {
			entry.SharePct = round1(float64(entry.RequestedGPUs) / float64(report.Summary.TotalAllocatable) * 100)
		}
		report.Teams = append(report.Teams, *entry)
	}
	sortTeams(report.Teams)

	if report.Summary.TotalAllocatable > 0 {
		report.Summary.RequestedPct = round1(float64(report.Summary.TotalRequested) / float64(report.Summary.TotalAllocatable) * 100)
	}
	report.Summary.EstimatedMonthlyCost = round2(report.Summary.EstimatedHourlyCost * hoursPerMonth)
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

// mergeWaste folds idle/zombie candidates in and updates the summary counts,
// the waste cost estimate, the per-team waste attribution and — for candidates
// bound to a concrete pod — the one-click release plan.
func (r *FinOpsReport) mergeWaste(waste *prometheus.GPUWasteReport) {
	if waste == nil {
		return
	}
	for _, candidate := range waste.Candidates {
		item := FinOpsWasteItem{
			GPUWasteCandidate:     candidate,
			EstimatedMonthlyWaste: round2(r.rateForCard(candidate.Card.Model) * hoursPerMonth),
		}
		item.SuggestedPlan = wasteReleasePlan(candidate, item.EstimatedMonthlyWaste, r.Summary.Currency, r.CostEnabled)
		r.WasteCandidates = append(r.WasteCandidates, item)
		switch candidate.Reason {
		case prometheus.GPUWasteReasonZombieAlloc:
			r.Summary.ZombieAllocGPUs++
		case prometheus.GPUWasteReasonFullyIdle:
			r.Summary.IdleCandidateGPUs++
		}
		r.Summary.EstimatedWastedMonthlyCost = round2(r.Summary.EstimatedWastedMonthlyCost + item.EstimatedMonthlyWaste)
		r.reconcileTeamWaste(candidate.Card.Namespace, candidate.Card.Pod)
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
		idleWaste := 0.0
		for _, card := range cardList {
			if card.HasUtilAvg && card.UtilAvg <= skewIdleUtilPct {
				idleWaste += r.rateForCard(card.Model) * hoursPerMonth
			}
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
			Workload:              workloads[key],
			EstimatedMonthlyWaste: round2(idleWaste),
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
