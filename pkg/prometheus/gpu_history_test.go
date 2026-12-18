package prometheus

import (
	"context"
	"math"
	"sort"
	"strings"
	"testing"

	"github.com/prometheus/common/model"
)

func gpuStream(values map[int64]float64) model.Matrix {
	pairs := make([]model.SamplePair, 0, len(values))
	for unix, value := range values {
		pairs = append(pairs, model.SamplePair{
			Timestamp: model.TimeFromUnix(unix),
			Value:     model.SampleValue(value),
		})
	}
	// Map iteration is random; a range query always returns ascending points.
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Timestamp < pairs[j].Timestamp })
	return model.Matrix{{Metric: model.Metric{}, Values: pairs}}
}

func TestGetGPUHistoryClusterWide(t *testing.T) {
	api := newGPUFakePromAPI()
	api.rangeResponses[gpuNodeFilter(dcgmUtilMetric, "", "avg")] = gpuStream(map[int64]float64{1700000000: 10, 1700000120: 20})
	api.rangeResponses[gpuNodeFilter(dcgmTempMetric, "", "avg")] = gpuStream(map[int64]float64{1700000000: 65})
	api.rangeResponses[gpuNodeFilter(dcgmPowerMetric, "", "sum")] = gpuStream(map[int64]float64{1700000000: 300})
	api.rangeResponses[gpuNodeFilter(dcgmFBUsedMetric, "", "avg")] = gpuStream(map[int64]float64{1700000000: 1024, 1700000120: 2048})
	api.rangeResponses[gpuNodeFilter(dcgmFBFreeMetric, "", "avg")] = gpuStream(map[int64]float64{1700000000: 3072, 1700000120: 2048})

	client := &Client{client: api}
	series, err := client.GetGPUHistory(context.Background(), "1h", "")
	if err != nil {
		t.Fatalf("GetGPUHistory() error = %v", err)
	}
	if !series.Available {
		t.Fatal("GetGPUHistory() available = false, want true")
	}
	if series.Node != "" {
		t.Errorf("Node = %q, want empty for a cluster-wide query", series.Node)
	}
	if len(series.UtilSeries) != 2 || series.UtilSeries[0].Value != 10 || series.UtilSeries[1].Value != 20 {
		t.Fatalf("UtilSeries = %+v, want 10 then 20", series.UtilSeries)
	}
	if len(series.TempSeries) != 1 || series.TempSeries[0].Value != 65 {
		t.Fatalf("TempSeries = %+v, want one 65 point", series.TempSeries)
	}
	if len(series.PowerSeries) != 1 || series.PowerSeries[0].Value != 300 {
		t.Fatalf("PowerSeries = %+v, want one 300 point", series.PowerSeries)
	}
	// 1024/(1024+3072) = 25%, 2048/(2048+2048) = 50%.
	if len(series.MemPctSeries) != 2 || series.MemPctSeries[0].Value != 25 || series.MemPctSeries[1].Value != 50 {
		t.Fatalf("MemPctSeries = %+v, want 25%% then 50%%", series.MemPctSeries)
	}
	if len(series.Warnings) != 0 {
		t.Fatalf("Warnings = %v, want none", series.Warnings)
	}
	if series.Window != "1h" {
		t.Fatalf("Window = %q, want 1h", series.Window)
	}
}

func TestGetGPUHistoryNodeScopedBuildsLabelAlternation(t *testing.T) {
	api := newGPUFakePromAPI()
	utilQuery := strings.Join([]string{
		`avg(DCGM_FI_DEV_GPU_UTIL{Hostname="gpu-a"})`,
		`avg(DCGM_FI_DEV_GPU_UTIL{node="gpu-a"})`,
		`avg(DCGM_FI_DEV_GPU_UTIL{instance="gpu-a"})`,
	}, " or ")
	api.rangeResponses[utilQuery] = gpuStream(map[int64]float64{1700000000: 42})

	client := &Client{client: api}
	series, err := client.GetGPUHistory(context.Background(), "15m", "gpu-a")
	if err != nil {
		t.Fatalf("GetGPUHistory() error = %v", err)
	}
	if !series.Available || len(series.UtilSeries) != 1 || series.UtilSeries[0].Value != 42 {
		t.Fatalf("UtilSeries = %+v available=%v, want one 42 point", series.UtilSeries, series.Available)
	}
	if series.Node != "gpu-a" {
		t.Fatalf("Node = %q, want gpu-a", series.Node)
	}
	found := false
	for _, call := range api.calls {
		if call == utilQuery {
			found = true
		}
	}
	if !found {
		t.Fatalf("queries = %v, want the Hostname|node|instance alternation for the util metric", api.calls)
	}
	// The other three metrics must also be scoped, not cluster-wide.
	for _, bare := range []string{"avg(DCGM_FI_DEV_GPU_TEMP)", "sum(DCGM_FI_DEV_POWER_USAGE)"} {
		for _, call := range api.calls {
			if call == bare {
				t.Fatalf("query %q is cluster-wide despite ?node=gpu-a", bare)
			}
		}
	}
}

func TestGetGPUHistoryBestEffortEmpty(t *testing.T) {
	client := &Client{client: newGPUFakePromAPI()}
	series, err := client.GetGPUHistory(context.Background(), "1h", "")
	if err != nil {
		t.Fatalf("GetGPUHistory() error = %v, want best-effort nil", err)
	}
	if series.Available {
		t.Fatal("Available = true with no DCGM series, want false")
	}
	for name, got := range map[string][]UsageDataPoint{
		"utilSeries":   series.UtilSeries,
		"memPctSeries": series.MemPctSeries,
		"tempSeries":   series.TempSeries,
		"powerSeries":  series.PowerSeries,
	} {
		if got == nil || len(got) != 0 {
			t.Errorf("%s = %#v, want an empty slice, not nil/error", name, got)
		}
	}
}

func TestGetGPUHistoryQueryErrorDegradesToWarning(t *testing.T) {
	api := newGPUFakePromAPI()
	utilQuery := gpuNodeFilter(dcgmUtilMetric, "", "avg")
	api.rangeErrors[utilQuery] = context.DeadlineExceeded
	api.rangeResponses[gpuNodeFilter(dcgmTempMetric, "", "avg")] = gpuStream(map[int64]float64{1700000000: 65})

	client := &Client{client: api}
	series, err := client.GetGPUHistory(context.Background(), "1h", "")
	if err != nil {
		t.Fatalf("GetGPUHistory() error = %v, want best-effort nil", err)
	}
	if !series.Available {
		t.Fatal("Available = false despite a healthy temperature series")
	}
	if len(series.UtilSeries) != 0 {
		t.Fatalf("UtilSeries = %+v, want empty after query failure", series.UtilSeries)
	}
	if len(series.TempSeries) != 1 {
		t.Fatalf("TempSeries = %+v, want one point", series.TempSeries)
	}
}

func TestGetGPUHistoryWindowWhitelist(t *testing.T) {
	client := &Client{client: newGPUFakePromAPI()}
	if _, err := client.GetGPUHistory(context.Background(), "9h", ""); err == nil {
		t.Fatal("GetGPUHistory(9h) succeeded, want whitelist rejection")
	}
	// An empty window falls back to the default instead of erroring.
	series, err := client.GetGPUHistory(context.Background(), "", "")
	if err != nil || series.Window != "1h" {
		t.Fatalf("GetGPUHistory(\"\") = %v, %v; want the 1h default", series, err)
	}
}

func TestGetGPUHistoryRejectsInvalidNodeNames(t *testing.T) {
	client := &Client{client: newGPUFakePromAPI()}
	invalid := []string{
		"GPU-A",           // uppercase
		"node a",          // whitespace
		`node-"} or 1==1`, // PromQL injection attempt
		"node-",           // trailing dash
		"-node",           // leading dash
	}
	for _, node := range invalid {
		if _, err := client.GetGPUHistory(context.Background(), "1h", node); err == nil {
			t.Errorf("GetGPUHistory(node=%q) succeeded, want rejection", node)
		}
	}
	// Empty means cluster-wide; a plain DNS-shaped name passes.
	for _, node := range []string{"gpu-a", "n", "node-1.a2b", ""} {
		if _, err := client.GetGPUHistory(context.Background(), "1h", node); err != nil {
			t.Errorf("GetGPUHistory(node=%q) error = %v, want accepted", node, err)
		}
	}
}

func TestGetGPUHistorySkipsNaNPoints(t *testing.T) {
	api := newGPUFakePromAPI()
	matrix := model.Matrix{{
		Metric: model.Metric{},
		Values: []model.SamplePair{
			{Timestamp: model.TimeFromUnix(1700000000), Value: model.SampleValue(42)},
			{Timestamp: model.TimeFromUnix(1700000120), Value: model.SampleValue(math.NaN())},
		},
	}}
	api.rangeResponses[gpuNodeFilter(dcgmUtilMetric, "", "avg")] = matrix

	client := &Client{client: api}
	series, err := client.GetGPUHistory(context.Background(), "1h", "")
	if err != nil {
		t.Fatalf("GetGPUHistory() error = %v", err)
	}
	if len(series.UtilSeries) != 1 || series.UtilSeries[0].Value != 42 {
		t.Fatalf("UtilSeries = %+v, want the single finite point", series.UtilSeries)
	}
}
