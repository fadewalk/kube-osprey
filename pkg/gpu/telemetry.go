package gpu

import (
	"strconv"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/prometheus"
)

const (
	// telemetryWindow is short enough that card readings stay close to real
	// time while riding out one missed scrape.
	telemetryWindow = "15m"
	// telemetryPromTimeout bounds the best-effort DCGM fetch behind the nodes
	// view; a slow Prometheus never stalls the response.
	telemetryPromTimeout = 8 * time.Second
)

// decorateTelemetry returns a copy of nodes with live DCGM readings attached:
// per-card Telemetry matched by UUID first and node + GPU index second, plus
// a per-node TelemetrySummary. The input slice is never mutated because it is
// owned by the shared snapshot cache.
func decorateTelemetry(nodes []NodeGPU, fleet *prometheus.GPUFleetMetrics) []NodeGPU {
	if fleet == nil || !fleet.Available || len(nodes) == 0 {
		return nodes
	}
	byUUID := make(map[string]*prometheus.GPUDCGMCardMetric, len(fleet.Cards))
	byNodeGPU := make(map[string]*prometheus.GPUDCGMCardMetric, len(fleet.Cards))
	for i := range fleet.Cards {
		card := &fleet.Cards[i]
		if card.UUID != "" {
			if _, exists := byUUID[card.UUID]; !exists {
				byUUID[card.UUID] = card
			}
		}
		if card.Node != "" && card.GPU != "" {
			key := card.Node + "/" + card.GPU
			if _, exists := byNodeGPU[key]; !exists {
				byNodeGPU[key] = card
			}
		}
	}

	out := make([]NodeGPU, len(nodes))
	for i := range nodes {
		node := &nodes[i]
		copyNode := *node
		if len(node.Cards) > 0 {
			cards := make([]Card, len(node.Cards))
			copy(cards, node.Cards)
			decorateCards(node.Name, cards, byUUID, byNodeGPU)
			copyNode.Cards = cards
		}
		copyNode.TelemetrySummary = nodeTelemetrySummary(copyNode.Cards)
		out[i] = copyNode
	}
	return out
}

// decorateCards attaches matched DCGM readings to the (already copied) cards.
func decorateCards(nodeName string, cards []Card, byUUID, byNodeGPU map[string]*prometheus.GPUDCGMCardMetric) {
	for i := range cards {
		matched := matchCardTelemetry(nodeName, &cards[i], byUUID, byNodeGPU)
		if matched == nil {
			continue
		}
		cards[i].Telemetry = &CardTelemetry{
			UtilPct:     matched.UtilInstant,
			MemUsedMiB:  matched.MemUsedMiB,
			MemTotalMiB: matched.MemTotalMiB,
			TempCelsius: matched.TempCelsius,
			PowerWatts:  matched.PowerWatts,
			XIDErrors:   matched.XIDErrors,
			Live:        true,
		}
	}
}

// matchCardTelemetry finds the DCGM series for one card: UUID first, then
// node + GPU index. MIG slice cards only match by UUID because their list
// index is a slice ordinal, not the GPU index DCGM reports.
func matchCardTelemetry(nodeName string, card *Card, byUUID, byNodeGPU map[string]*prometheus.GPUDCGMCardMetric) *prometheus.GPUDCGMCardMetric {
	if card.UUID != "" {
		if matched, ok := byUUID[card.UUID]; ok {
			return matched
		}
	}
	if card.MIGProfile == "" && card.Index >= 0 {
		if matched, ok := byNodeGPU[nodeName+"/"+strconv.Itoa(card.Index)]; ok {
			return matched
		}
	}
	return nil
}

// nodeTelemetrySummary aggregates card telemetry for the node header. It
// returns nil when no card matched a DCGM series, so "no data" stays
// distinguishable from a row of zeros.
func nodeTelemetrySummary(cards []Card) *NodeTelemetrySummary {
	var summary *NodeTelemetrySummary
	count := 0
	for i := range cards {
		telemetry := cards[i].Telemetry
		if telemetry == nil {
			continue
		}
		if summary == nil {
			summary = &NodeTelemetrySummary{Live: true}
		}
		count++
		summary.AvgUtilPct += telemetry.UtilPct
		if telemetry.TempCelsius > summary.MaxTempCelsius {
			summary.MaxTempCelsius = telemetry.TempCelsius
		}
		summary.TotalPowerWatts += telemetry.PowerWatts
		summary.MemUsedMiB += telemetry.MemUsedMiB
		summary.MemTotalMiB += telemetry.MemTotalMiB
	}
	if summary == nil {
		return nil
	}
	summary.AvgUtilPct /= float64(count)
	return summary
}
