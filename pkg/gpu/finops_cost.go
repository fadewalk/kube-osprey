package gpu

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	corev1 "k8s.io/api/core/v1"
)

// This file adds the commercial layer of the FinOps report: reference hourly
// rates per card model, currency handling, estimated costs for namespaces and
// teams, and the one-click release plan attached to waste candidates. Pricing
// is deliberately static and conservative — it estimates, never bills — and
// every path degrades to the unknown-model default instead of failing.

// Supported report currencies.
const (
	CurrencyUSD = "USD"
	CurrencyCNY = "CNY"
	// hoursPerMonth is the FinOps convention for monthly estimates.
	hoursPerMonth = 730.0
	// unassignedTeam buckets GPU spend of pods without any team label.
	unassignedTeam = "unassigned"
)

// modelRates lists reference hourly rates per card (whole GPU, on-demand
// cloud-equivalent). Matching is case-insensitive substring, most specific
// pattern first: "A100" must win over the shorter "A10" pattern.
var modelRates = []struct {
	pattern string
	usd     float64
	cny     float64
}{
	{"H100", 3.50, 25},
	{"H800", 3.50, 25},
	{"GH200", 3.50, 25},
	{"B200", 3.50, 25},
	{"A100", 2.20, 16},
	{"A800", 2.20, 16},
	{"L40", 1.40, 10}, // covers L40 and L40S
	{"A40", 1.40, 10},
	{"V100", 1.00, 7},
	{"L4", 0.75, 5.5},
	{"A10", 0.75, 5.5},
	{"T4", 0.35, 2.5},
}

const (
	unknownModelRateUSD = 1.50
	unknownModelRateCNY = 11.0
)

// modelHourlyRate resolves the reference hourly rate of one card model in the
// requested currency. An empty or unrecognized model falls back to the default
// rate, so a fleet without model labels still gets an estimate.
func modelHourlyRate(model, currency string) float64 {
	upper := strings.ToUpper(model)
	for _, rate := range modelRates {
		if strings.Contains(upper, rate.pattern) {
			if currency == CurrencyCNY {
				return rate.cny
			}
			return rate.usd
		}
	}
	if currency == CurrencyCNY {
		return unknownModelRateCNY
	}
	return unknownModelRateUSD
}

// TeamGPUAllocation is one team's GPU footprint, aggregated from pod labels so
// cost can be charged to the people who asked for the cards.
type TeamGPUAllocation struct {
	Team          string  `json:"team"`
	RequestedGPUs int     `json:"requestedGpus"`
	Pods          int     `json:"pods"`
	SharePct      float64 `json:"sharePct"`
	// WasteGPUs counts idle/zombie candidate cards held by the team's pods
	// (zero when DCGM is unavailable).
	WasteGPUs            int      `json:"wasteGpus"`
	Namespaces           []string `json:"namespaces"`
	EstimatedHourlyCost  float64  `json:"estimatedHourlyCost"`
	EstimatedMonthlyCost float64  `json:"estimatedMonthlyCost"`
}

// teamLabelPriority is the label order a team name is resolved by. The
// product-prefixed key wins over generic conventions; "unassigned" collects
// everything without any of these labels.
var teamLabelPriority = []string{
	"kube-osprey.io/team",
	"team",
	"owner",
	"cost-center",
	"app.kubernetes.io/part-of",
}

// teamOfPod resolves the owning team of a GPU pod by label priority.
func teamOfPod(pod *corev1.Pod) string {
	for _, key := range teamLabelPriority {
		if value := strings.TrimSpace(pod.Labels[key]); value != "" {
			return value
		}
	}
	return unassignedTeam
}

// rateForCard picks the billing rate of one card: the explicit override when
// set, otherwise the model's reference rate in the report currency. It returns
// 0 when cost display is off, keeping waste and skew money estimates empty.
func (r *FinOpsReport) rateForCard(model string) float64 {
	if !r.CostEnabled {
		return 0
	}
	if r.Summary.HourlyRate > 0 {
		return r.Summary.HourlyRate
	}
	return modelHourlyRate(model, r.Summary.Currency)
}

// wasteReleasePlan builds the one-click remediation for a waste candidate: a
// pre-filled delete_resource step that the change-plan approval flow accepts
// verbatim. Cards without a pod or namespace cannot be released this way and
// get no plan. The summary quotes the monthly saving when cost display is on;
// otherwise it sticks to the released card count, SM utilization and memory
// footprint, never mentioning money.
func wasteReleasePlan(candidate prometheus.GPUWasteCandidate, monthlyWaste float64, currency string, costEnabled bool) *SuggestedChangePlan {
	pod, namespace := candidate.Card.Pod, candidate.Card.Namespace
	if pod == "" || namespace == "" {
		return nil
	}
	var kind string
	switch candidate.Reason {
	case prometheus.GPUWasteReasonFullyIdle:
		kind = "idle"
	case prometheus.GPUWasteReasonZombieAlloc:
		kind = "zombie"
	default:
		return nil
	}
	card := candidate.Card
	detail := strings.TrimSpace(candidate.Detail)
	var summary string
	if costEnabled {
		summary = detail +
			". Estimated saving: " + money(monthlyWaste) + " " + currency + "/month (card " + card.Model +
			" on " + card.Node + "). " + candidate.Recommendation
	} else {
		summary = detail +
			". Releases 1 " + kind + " card (" + card.Model + " on " + card.Node +
			", avg SM utilization " + strconv.FormatFloat(card.UtilAvg, 'f', 1, 64) + "%" +
			", " + strconv.FormatFloat(card.MemUsedMiB, 'f', 0, 64) + " MiB memory used)" +
			". " + candidate.Recommendation
	}
	return &SuggestedChangePlan{
		Title:   "Release " + kind + " GPU pod " + namespace + "/" + pod,
		Summary: summary,
		Steps: []SuggestedPlanStep{{
			// Args mirror the delete_resource schema in pkg/ai/tools.go
			// (properties kind/name/namespace, required kind+name), so the
			// plan passes changeplan.AppendStep validation unchanged.
			ToolName:    "delete_resource",
			Description: "Delete " + kind + " GPU pod " + namespace + "/" + pod + " holding card " + card.Model + " on node " + card.Node + ".",
			Args: map[string]string{
				"kind":      "Pod",
				"name":      pod,
				"namespace": namespace,
			},
		}},
	}
}

// reconcileTeamWaste counts waste candidate cards back onto the team that
// holds their pod. Candidates that cannot be matched to a known GPU pod are
// skipped rather than misattributed.
func (r *FinOpsReport) reconcileTeamWaste(namespace, pod string) {
	if r.teamByPod == nil || pod == "" || namespace == "" {
		return
	}
	team, ok := r.teamByPod[namespace+"/"+pod]
	if !ok {
		return
	}
	for i := range r.Teams {
		if r.Teams[i].Team == team {
			r.Teams[i].WasteGPUs++
			return
		}
	}
}

// normalizeFinOpsCurrency validates and canonicalizes the currency option.
// Empty defaults to USD; anything but USD/CNY is rejected.
func normalizeFinOpsCurrency(currency string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "":
		return CurrencyUSD, true
	case CurrencyUSD, CurrencyCNY:
		return strings.ToUpper(strings.TrimSpace(currency)), true
	default:
		return "", false
	}
}

// validHourlyRate rejects negative, NaN and infinite overrides; zero means
// "derive per card model".
func validHourlyRate(rate float64) bool {
	return rate >= 0 && !math.IsNaN(rate) && !math.IsInf(rate, 0)
}

// sortTeams orders teams by estimated hourly cost so the most expensive team
// leads the report.
func sortTeams(teams []TeamGPUAllocation) {
	sort.Slice(teams, func(i, j int) bool {
		if teams[i].EstimatedHourlyCost != teams[j].EstimatedHourlyCost {
			return teams[i].EstimatedHourlyCost > teams[j].EstimatedHourlyCost
		}
		return teams[i].Team < teams[j].Team
	})
}

// round2 keeps money fields stable for JSON consumers and tests.
func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// money formats an amount with two decimals for plan summaries.
func money(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
