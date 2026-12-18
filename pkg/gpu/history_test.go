package gpu

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/prometheus"
)

func historyTestCluster(prom *prometheus.Client) *cluster.ClientSet {
	return &cluster.ClientSet{Name: "hist-test", PromClient: prom}
}

func TestGetHistoryDegradedWithoutPrometheus(t *testing.T) {
	cs := historyTestCluster(nil)
	handler := gpuGinHandler(cs, NewHandler().GetHistory)

	response := serveGin(t, handler, "/gpu/history")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with a degraded body", response.Code)
	}
	var series prometheus.GPUHistorySeries
	if err := json.Unmarshal(response.Body.Bytes(), &series); err != nil {
		t.Fatalf("response is not a GPUHistorySeries: %v", err)
	}
	if series.Available {
		t.Error("available = true without Prometheus, want false")
	}
	if series.UtilSeries == nil || series.MemPctSeries == nil || series.TempSeries == nil || series.PowerSeries == nil {
		t.Error("degraded series must be empty slices, not nil")
	}
	if len(series.Warnings) == 0 {
		t.Error("degraded response must explain why history is unavailable")
	}

	// The default window is filled in even in the degraded response.
	if series.Window != "1h" {
		t.Errorf("window = %q, want the 1h default", series.Window)
	}
}

func TestGetHistoryRejectsUnsupportedWindow(t *testing.T) {
	cs := historyTestCluster(nil)
	handler := gpuGinHandler(cs, NewHandler().GetHistory)

	response := serveGin(t, handler, "/gpu/history?window=42d")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an unsupported window", response.Code)
	}
}

func TestGetHistoryServesNodeScopedTrends(t *testing.T) {
	prom := newTestPromClient(t, map[string]string{"Hostname": "gpu-a"})
	cs := historyTestCluster(prom)
	handler := gpuGinHandler(cs, NewHandler().GetHistory)

	response := serveGin(t, handler, "/gpu/history?window=15m&node=gpu-a")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	var series prometheus.GPUHistorySeries
	if err := json.Unmarshal(response.Body.Bytes(), &series); err != nil {
		t.Fatalf("response is not a GPUHistorySeries: %v", err)
	}
	if !series.Available {
		t.Fatal("available = false, want true with DCGM range data")
	}
	if series.Node != "gpu-a" || series.Window != "15m" {
		t.Fatalf("node/window = %q/%q, want gpu-a/15m", series.Node, series.Window)
	}
	if len(series.UtilSeries) != 2 || series.UtilSeries[0].Value != 10 || series.UtilSeries[1].Value != 20 {
		t.Fatalf("utilSeries = %+v, want the two canned points", series.UtilSeries)
	}
	if len(series.MemPctSeries) != 2 {
		t.Fatalf("memPctSeries = %+v, want derived from used/free", series.MemPctSeries)
	}
}

func TestGetHistoryRejectsInvalidNodeName(t *testing.T) {
	prom := newTestPromClient(t, nil)
	cs := historyTestCluster(prom)
	handler := gpuGinHandler(cs, NewHandler().GetHistory)

	// "BAD NODE\"} or 1==1", URL-encoded so the request itself is well formed
	// and the rejection happens on the decoded value.
	response := serveGin(t, handler, "/gpu/history?node=BAD%20NODE%22%7D%20or%201%3D%3D1")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a PromQL injection attempt", response.Code)
	}
}
