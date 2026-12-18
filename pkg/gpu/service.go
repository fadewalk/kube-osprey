package gpu

import (
	"context"
	"fmt"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// This file exposes the GPU read models as plain Go services with no HTTP
// coupling, so the AI assistant and MCP server can build the same views the
// gin handlers serve. Cluster access stays the caller's duty — these functions
// trust an already-authorized *cluster.ClientSet. Per-user signals (the
// diagnosis log gating) are the one exception and keep being enforced here.

// BuildOverview rolls the fleet up into the numbers a landing page needs.
func BuildOverview(ctx context.Context, cs *cluster.ClientSet, clusterName string, refresh bool) (Overview, error) {
	if cs == nil {
		return Overview{}, fmt.Errorf("cluster %q has no client set", clusterName)
	}
	snap := snapshotFor(ctx, cs, refresh)
	if snap.nodesErr != nil {
		return Overview{}, snap.nodesErr
	}
	overview := Overview{Nodes: len(snap.nodes)}
	for i := range snap.nodes {
		n := &snap.nodes[i]
		overview.Capacity += n.Allocatable
		overview.Allocated += n.Allocated
		overview.Free += n.Free
		if n.Quarantined || !n.Ready {
			overview.QuarantinedNodes++
		} else {
			overview.HealthyNodes++
		}
	}
	if snap.queueErr == nil {
		overview.PendingGPUJobs = len(snap.queued)
	}
	return overview, nil
}

// BuildNodes returns every GPU-capable node with its cards, health and — when
// the cluster exposes DCGM metrics — live card telemetry. nodeFilter,
// nsFilter and podFilter narrow the cached snapshot in memory (exact node
// name; a card owner matching the exact pod and, when given, namespace), so
// filtering costs no extra Kubernetes reads.
func BuildNodes(ctx context.Context, cs *cluster.ClientSet, clusterName string, nodeFilter, nsFilter, podFilter string, refresh bool) ([]NodeGPU, error) {
	if cs == nil {
		return nil, fmt.Errorf("cluster %q has no client set", clusterName)
	}
	snap := snapshotFor(ctx, cs, refresh)
	if snap.nodesErr != nil {
		return nil, snap.nodesErr
	}
	nodes := filterNodeGPUs(snap.nodes, nodeFilter, nsFilter, podFilter)
	if cs.PromClient != nil {
		// Best-effort live telemetry: any failure or empty DCGM result leaves
		// Telemetry nil rather than failing the view.
		promCtx, cancel := context.WithTimeout(ctx, telemetryPromTimeout)
		fleet, err := cs.PromClient.GetDCGMCardMetrics(promCtx, telemetryWindow)
		cancel()
		if err == nil && fleet.Available {
			nodes = decorateTelemetry(nodes, fleet)
		}
	}
	if nodes == nil {
		nodes = []NodeGPU{}
	}
	return nodes, nil
}

// BuildQueue explains why GPU workloads are not scheduled yet.
func BuildQueue(ctx context.Context, cs *cluster.ClientSet, clusterName string, refresh bool) (QueueReport, error) {
	if cs == nil {
		return QueueReport{}, fmt.Errorf("cluster %q has no client set", clusterName)
	}
	snap := snapshotFor(ctx, cs, refresh)
	if snap.queueErr != nil {
		return QueueReport{}, snap.queueErr
	}
	// buildQueueReport stamps GroupKey onto the pods; hand it a copy so the
	// cached snapshot stays immutable.
	queued := make([]QueuedPod, len(snap.queued))
	copy(queued, snap.queued)
	return buildQueueReport(queued), nil
}

// BuildDiagnosisForUser returns the evidence-backed GPU fault triage for one
// cluster. The shared snapshot contributes only public K8s state; per-user
// enrichment (pod log fingerprints gated by that user's pods/log RBAC) is
// merged into a fresh report and never written back into the shared cache, so
// findings derived from one user's log access cannot leak into another user's
// report.
func BuildDiagnosisForUser(ctx context.Context, cs *cluster.ClientSet, clusterName string, user model.User, refresh bool) (DiagnosisReport, error) {
	if cs == nil {
		return DiagnosisReport{}, fmt.Errorf("cluster %q has no client set", clusterName)
	}
	snap := snapshotFor(ctx, cs, refresh)
	if snap.nodesErr != nil {
		return DiagnosisReport{}, snap.nodesErr
	}
	report := snap.diagnosisReport()
	enrichDiagnosisLive(ctx, cs, user, snap, &report)
	return report, nil
}

// FinOpsOptions steers the FinOps report build. Zero values select the
// defaults: 1h window, 15% idle threshold, USD, per-model reference rates.
type FinOpsOptions struct {
	Window        string
	UtilThreshold float64
	// Currency is USD (default) or CNY; anything else is rejected.
	Currency string
	// HourlyRate overrides the per-card price for every card; <= 0 mixes the
	// built-in per-model reference rates.
	HourlyRate float64
	// CostDisplayEnabled toggles the money estimates. nil resolves against the
	// stored general setting (model.IsFinopsCostDisplayEnabled), which fails
	// open to true without a database.
	CostDisplayEnabled *bool
	Refresh            bool
}

// BuildFinOps answers "where did the GPU budget go, and how much of it is
// being wasted?" with default pricing (USD, per-model reference rates). The
// signature is frozen for the existing pkg/ai and pkg/mcpserver callers; new
// pricing-aware callers use BuildFinOpsWithOptions.
func BuildFinOps(ctx context.Context, cs *cluster.ClientSet, clusterName string, window string, utilThreshold float64, refresh bool) (*FinOpsReport, error) {
	return BuildFinOpsWithOptions(ctx, cs, clusterName, FinOpsOptions{
		Window:        window,
		UtilThreshold: utilThreshold,
		Refresh:       refresh,
	})
}

// BuildFinOpsWithOptions is the pricing-aware FinOps build: reference hourly
// rates (or an explicit override) estimate namespace/team cost and monthly
// waste, and waste candidates bound to a pod carry a one-click release plan.
// window reuses the shared whitelist and utilThreshold is validated against
// [0,100] for direct (non-HTTP) callers. Prometheus absence or empty DCGM
// series degrade the DCGM sections, never the static cost estimate.
func BuildFinOpsWithOptions(ctx context.Context, cs *cluster.ClientSet, clusterName string, opts FinOpsOptions) (*FinOpsReport, error) {
	if cs == nil {
		return nil, fmt.Errorf("cluster %q has no client set", clusterName)
	}
	if opts.Window == "" {
		opts.Window = defaultFinOpsWindow
	}
	if !finOpsWindows[opts.Window] {
		return nil, fmt.Errorf("unsupported window %q: must be one of 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 7d", opts.Window)
	}
	if opts.UtilThreshold < 0 || opts.UtilThreshold > 100 {
		return nil, fmt.Errorf("utilThreshold must be a number between 0 and 100")
	}
	currency, ok := normalizeFinOpsCurrency(opts.Currency)
	if !ok {
		return nil, fmt.Errorf("currency must be %s or %s", CurrencyUSD, CurrencyCNY)
	}
	if !validHourlyRate(opts.HourlyRate) {
		return nil, fmt.Errorf("hourlyRate must be a non-negative number")
	}

	snap := snapshotFor(ctx, cs, opts.Refresh)
	if snap.nodesErr != nil {
		return nil, snap.nodesErr
	}
	report := buildFinOpsStatic(clusterName, snap.nodes, snap.gpuPods, snap.generatedAt, opts.Window, opts.UtilThreshold, currency, opts.HourlyRate)

	// The cost display toggle defaults to the stored general setting; an
	// explicit option overrides it (tests, forced builds). Stripping before
	// the DCGM merges keeps waste and skew money-free via rateForCard.
	costEnabled := model.IsFinopsCostDisplayEnabled()
	if opts.CostDisplayEnabled != nil {
		costEnabled = *opts.CostDisplayEnabled
	}
	report.CostEnabled = costEnabled
	if !costEnabled {
		report.stripCosts()
	}

	if cs.PromClient == nil {
		report.markPromUnavailable("prometheus is not configured for this cluster; showing static allocation only")
		return report, nil
	}

	promCtx, cancel := context.WithTimeout(ctx, finOpsPromTimeout)
	defer cancel()
	fleet, fleetErr := cs.PromClient.GetDCGMCardMetrics(promCtx, opts.Window)
	waste, wasteErr := cs.PromClient.GetIdleGPUCandidates(promCtx, opts.Window, opts.UtilThreshold)
	inference, inferenceErr := cs.PromClient.GetInferenceMetrics(promCtx, opts.Window)
	report.mergeProm(fleet, fleetErr, waste, wasteErr, inference, inferenceErr)
	if report.DCGMAvailable && fleet != nil {
		report.mergeSkew(fleet.Cards, snap.gpuPods, snap.workloads)
	}
	return report, nil
}

// filterNodeGPUs narrows a snapshot's node list in memory: an exact node
// name, and/or a pod (with optional namespace) that must hold at least one
// card on the node. No filter means the input is returned unchanged.
func filterNodeGPUs(nodes []NodeGPU, nodeFilter, nsFilter, podFilter string) []NodeGPU {
	if nodeFilter == "" && nsFilter == "" && podFilter == "" {
		return nodes
	}
	out := make([]NodeGPU, 0, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		if nodeFilter != "" && node.Name != nodeFilter {
			continue
		}
		if (podFilter != "" || nsFilter != "") && !nodeHoldsPod(node, nsFilter, podFilter) {
			continue
		}
		out = append(out, *node)
	}
	return out
}

// nodeHoldsPod reports whether any card on the node is held by the given pod
// (and namespace, when set). Shared cards are covered through Owners, not
// just the primary Owner.
func nodeHoldsPod(node *NodeGPU, nsFilter, podFilter string) bool {
	for i := range node.Cards {
		card := &node.Cards[i]
		if card.Owner != nil && ownerMatchesFilters(card.Owner, nsFilter, podFilter) {
			return true
		}
		for j := range card.Owners {
			if ownerMatchesFilters(&card.Owners[j], nsFilter, podFilter) {
				return true
			}
		}
	}
	return false
}

func ownerMatchesFilters(owner *CardOwner, nsFilter, podFilter string) bool {
	if podFilter != "" && owner.Pod != podFilter {
		return false
	}
	if nsFilter != "" && owner.Namespace != nsFilter {
		return false
	}
	return podFilter != "" || nsFilter != ""
}
