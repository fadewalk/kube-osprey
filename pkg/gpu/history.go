package gpu

import (
	"context"
	"fmt"
	"net/http"

	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	"github.com/gin-gonic/gin"
)

// defaultHistoryWindow matches the Prometheus client's default, so an omitted
// ?window= behaves the same through the handler and the client.
const defaultHistoryWindow = "1h"

// GetHistory serves GET /gpu/history: DCGM utilization, framebuffer,
// temperature and power trends over a whitelisted window, for the whole fleet
// or one node (?node=). Everything is best-effort: no Prometheus degrades to
// Available=false instead of an error, and an unsupported window or node name
// is rejected with 400 rather than interpolated into PromQL.
func (h *Handler) GetHistory(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	window := c.Query("window")
	if window == "" {
		window = defaultHistoryWindow
	}
	if !finOpsWindows[window] {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
			"unsupported window %q: must be one of 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 7d", window)})
		return
	}
	node := c.Query("node")

	if cs.PromClient == nil {
		// Degrade instead of erroring: the page renders an empty chart.
		c.JSON(http.StatusOK, &prometheus.GPUHistorySeries{
			Window:       window,
			Node:         node,
			UtilSeries:   []prometheus.UsageDataPoint{},
			MemPctSeries: []prometheus.UsageDataPoint{},
			TempSeries:   []prometheus.UsageDataPoint{},
			PowerSeries:  []prometheus.UsageDataPoint{},
			Warnings:     []string{"prometheus is not configured for this cluster; GPU history is unavailable"},
		})
		return
	}

	promCtx, cancel := context.WithTimeout(c.Request.Context(), finOpsPromTimeout)
	defer cancel()
	series, err := cs.PromClient.GetGPUHistory(promCtx, window, node)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, series)
}
