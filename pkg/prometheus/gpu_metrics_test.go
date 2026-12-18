package prometheus

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

// gpuFakePromAPI mimics a Prometheus API for the GPU/inference queries: exact
// query matches return the registered value or error, anything else behaves
// like a metric that is not present (empty vector, no error). Range queries
// follow the same contract through rangeResponses / rangeErrors.
type gpuFakePromAPI struct {
	queryResponses map[string]model.Value
	queryErrors    map[string]error
	rangeResponses map[string]model.Value
	rangeErrors    map[string]error
	calls          []string
}

func newGPUFakePromAPI() *gpuFakePromAPI {
	return &gpuFakePromAPI{
		queryResponses: map[string]model.Value{},
		queryErrors:    map[string]error{},
		rangeResponses: map[string]model.Value{},
		rangeErrors:    map[string]error{},
	}
}

func (f *gpuFakePromAPI) Query(ctx context.Context, query string, _ time.Time, _ ...v1.Option) (model.Value, v1.Warnings, error) {
	f.calls = append(f.calls, query)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err, ok := f.queryErrors[query]; ok {
		return nil, nil, err
	}
	if value, ok := f.queryResponses[query]; ok {
		return value, nil, nil
	}
	return model.Vector{}, nil, nil
}

func (f *gpuFakePromAPI) QueryRange(ctx context.Context, query string, _ v1.Range, _ ...v1.Option) (model.Value, v1.Warnings, error) {
	f.calls = append(f.calls, query)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err, ok := f.rangeErrors[query]; ok {
		return nil, nil, err
	}
	if value, ok := f.rangeResponses[query]; ok {
		return value, nil, nil
	}
	return model.Matrix{}, nil, nil
}

func gpuSample(labels model.LabelSet, value float64) *model.Sample {
	return &model.Sample{
		Metric: model.Metric(labels),
		Value:  model.SampleValue(value),
	}
}

func gpuVector(samples ...*model.Sample) model.Vector {
	return model.Vector(samples)
}

// fakeNetError models a connection-level failure (implements net.Error).
type fakeNetError struct{}

func (fakeNetError) Error() string   { return "connection refused" }
func (fakeNetError) Timeout() bool   { return false }
func (fakeNetError) Temporary() bool { return false }

func TestGetDCGMCardMetricsMerging(t *testing.T) { //nolint:gocyclo // one scenario per merge/fallback branch
	utilLabels := []model.LabelSet{
		{"__name__": dcgmUtilMetric, "gpu": "0", "UUID": "GPU-AAA", "Hostname": "node-a", "pod": "llm-a", "namespace": "team-a"},
		{"__name__": dcgmUtilMetric, "gpu": "1", "UUID": "GPU-BBB", "node": "node-b", "exported_pod": "llm-b", "exported_namespace": "team-b"},
		{"__name__": dcgmUtilMetric, "gpu": "2", "instance": "node-c"},
	}
	utilValues := []float64{80, 3, 50}
	avgValues := []float64{70, 1.5, 40}
	usedValues := []float64{1024, 4096, 2}
	freeValues := []float64{4096, 0, 8190}
	tempValues := []float64{65, 45, 40}
	powerValues := []float64{300, 50, 42}
	xidValues := []float64{0, 0, 13}

	makeVector := func(name string, values []float64) model.Vector {
		samples := make([]*model.Sample, 0, len(utilLabels))
		for i, labels := range utilLabels {
			merged := model.LabelSet{}
			for k, v := range labels {
				merged[k] = v
			}
			merged[model.LabelName("__name__")] = model.LabelValue(name)
			samples = append(samples, gpuSample(merged, values[i]))
		}
		return gpuVector(samples...)
	}

	api := newGPUFakePromAPI()
	api.queryResponses[dcgmUtilMetric] = makeVector(dcgmUtilMetric, utilValues)
	api.queryResponses[avgOverTimeQuery(dcgmUtilMetric, "1h")] = makeVector(dcgmUtilMetric, avgValues)
	api.queryResponses[dcgmFBUsedMetric] = makeVector(dcgmFBUsedMetric, usedValues)
	api.queryResponses[dcgmFBFreeMetric] = makeVector(dcgmFBFreeMetric, freeValues)
	api.queryResponses[dcgmTempMetric] = makeVector(dcgmTempMetric, tempValues)
	api.queryResponses[dcgmPowerMetric] = makeVector(dcgmPowerMetric, powerValues)
	api.queryResponses[dcgmXIDMetric] = makeVector(dcgmXIDMetric, xidValues)

	client := &Client{client: api}
	fleet, err := client.GetDCGMCardMetrics(context.Background(), "1h")
	if err != nil {
		t.Fatalf("GetDCGMCardMetrics() error = %v", err)
	}
	if !fleet.Available {
		t.Fatalf("GetDCGMCardMetrics() available = false, want true")
	}
	if len(fleet.Warnings) != 0 {
		t.Fatalf("GetDCGMCardMetrics() warnings = %v, want none", fleet.Warnings)
	}
	if len(fleet.Cards) != 3 {
		t.Fatalf("GetDCGMCardMetrics() cards = %d, want 3", len(fleet.Cards))
	}
	if fleet.Window != "1h" {
		t.Fatalf("GetDCGMCardMetrics() window = %q, want 1h", fleet.Window)
	}

	byUUID := map[string]GPUDCGMCardMetric{}
	for _, card := range fleet.Cards {
		byUUID[card.UUID] = card
	}

	cardA, ok := byUUID["GPU-AAA"]
	if !ok {
		t.Fatalf("GetDCGMCardMetrics() missing card GPU-AAA in %v", fleet.Cards)
	}
	if cardA.Node != "node-a" || cardA.GPU != "0" || cardA.Pod != "llm-a" || cardA.Namespace != "team-a" {
		t.Fatalf("GetDCGMCardMetrics() card GPU-AAA identity = %#v", cardA)
	}
	if cardA.UtilInstant != 80 || cardA.UtilAvg != 70 || !cardA.HasUtilAvg {
		t.Fatalf("GetDCGMCardMetrics() card GPU-AAA utilization = %#v", cardA)
	}
	if cardA.MemUsedMiB != 1024 || cardA.MemFreeMiB != 4096 || cardA.MemTotalMiB != 5120 {
		t.Fatalf("GetDCGMCardMetrics() card GPU-AAA memory = %#v", cardA)
	}
	if cardA.TempCelsius != 65 || cardA.PowerWatts != 300 || cardA.XIDErrors != 0 {
		t.Fatalf("GetDCGMCardMetrics() card GPU-AAA health = %#v", cardA)
	}

	// exported_pod / exported_namespace must be picked up as pod / namespace.
	cardB, ok := byUUID["GPU-BBB"]
	if !ok {
		t.Fatalf("GetDCGMCardMetrics() missing card GPU-BBB in %v", fleet.Cards)
	}
	if cardB.Node != "node-b" || cardB.Pod != "llm-b" || cardB.Namespace != "team-b" {
		t.Fatalf("GetDCGMCardMetrics() card GPU-BBB identity = %#v", cardB)
	}
	if cardB.UtilInstant != 3 || cardB.UtilAvg != 1.5 || !cardB.HasUtilAvg {
		t.Fatalf("GetDCGMCardMetrics() card GPU-BBB utilization = %#v", cardB)
	}
	if cardB.MemUsedMiB != 4096 || cardB.MemFreeMiB != 0 || cardB.MemTotalMiB != 4096 {
		t.Fatalf("GetDCGMCardMetrics() card GPU-BBB memory = %#v", cardB)
	}

	// No UUID: merged by node + gpu index, node resolved from the instance label.
	cardC, ok := byUUID[""]
	if !ok || cardC.Node != "node-c" || cardC.GPU != "2" {
		t.Fatalf("GetDCGMCardMetrics() card node-c/2 = %#v (all cards: %v)", cardC, fleet.Cards)
	}
	if cardC.MemUsedMiB != 2 || cardC.MemFreeMiB != 8190 || cardC.MemTotalMiB != 8192 {
		t.Fatalf("GetDCGMCardMetrics() card node-c/2 memory = %#v", cardC)
	}
	if cardC.XIDErrors != 13 {
		t.Fatalf("GetDCGMCardMetrics() card node-c/2 xid = %v, want 13", cardC.XIDErrors)
	}

	// The window average query must use the whitelisted window verbatim.
	foundAvg := false
	for _, query := range api.calls {
		if query == avgOverTimeQuery(dcgmUtilMetric, "1h") {
			foundAvg = true
		}
	}
	if !foundAvg {
		t.Fatalf("GetDCGMCardMetrics() did not run avg query, calls = %v", api.calls)
	}
}

func TestGetDCGMCardMetricsGracefulDegradation(t *testing.T) {
	t.Run("no DCGM metrics at all", func(t *testing.T) {
		api := newGPUFakePromAPI()
		client := &Client{client: api}

		fleet, err := client.GetDCGMCardMetrics(context.Background(), "6h")
		if err != nil {
			t.Fatalf("GetDCGMCardMetrics() error = %v, want nil", err)
		}
		if fleet.Available {
			t.Fatalf("GetDCGMCardMetrics() available = true, want false")
		}
		if len(fleet.Cards) != 0 {
			t.Fatalf("GetDCGMCardMetrics() cards = %v, want empty", fleet.Cards)
		}
		if fleet.Window != "6h" {
			t.Fatalf("GetDCGMCardMetrics() window = %q, want 6h", fleet.Window)
		}
	})

	t.Run("single query failures degrade to warnings", func(t *testing.T) {
		api := newGPUFakePromAPI()
		api.queryErrors[dcgmUtilMetric] = fakeNetError{}
		api.queryErrors[avgOverTimeQuery(dcgmUtilMetric, "1h")] = &v1.Error{Msg: "query timeout"}
		api.queryResponses[dcgmFBUsedMetric] = gpuVector(gpuSample(model.LabelSet{
			"__name__": dcgmFBUsedMetric, "gpu": "0", "UUID": "GPU-AAA", "node": "node-a",
		}, 512))
		client := &Client{client: api}

		fleet, err := client.GetDCGMCardMetrics(context.Background(), "1h")
		if err != nil {
			t.Fatalf("GetDCGMCardMetrics() error = %v, want nil", err)
		}
		if len(fleet.Warnings) != 2 {
			t.Fatalf("GetDCGMCardMetrics() warnings = %v, want 2", fleet.Warnings)
		}
		if !fleet.Available || len(fleet.Cards) != 1 {
			t.Fatalf("GetDCGMCardMetrics() = %#v, want 1 available card", fleet)
		}
		if fleet.Cards[0].UUID != "GPU-AAA" || fleet.Cards[0].MemUsedMiB != 512 || fleet.Cards[0].HasUtilAvg {
			t.Fatalf("GetDCGMCardMetrics() card = %#v", fleet.Cards[0])
		}
	})
}

func TestGetDCGMCardMetricsContextCanceled(t *testing.T) {
	api := newGPUFakePromAPI()
	client := &Client{client: api}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	fleet, err := client.GetDCGMCardMetrics(ctx, "1h")
	if err != nil {
		t.Fatalf("GetDCGMCardMetrics() error = %v, want nil (graceful degradation)", err)
	}
	if fleet.Available || len(fleet.Cards) != 0 {
		t.Fatalf("GetDCGMCardMetrics() = %#v, want unavailable with empty cards", fleet)
	}
	if len(fleet.Warnings) == 0 {
		t.Fatalf("GetDCGMCardMetrics() warnings = %v, want cancellation warning", fleet.Warnings)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("context state unexpected: %v", ctx.Err())
	}
}

func TestGetIdleGPUCandidates(t *testing.T) {
	avgLabels := []model.LabelSet{
		{"gpu": "0", "UUID": "GPU-IDLE", "node": "node-a", "pod": "queued-job", "namespace": "team-a"},
		{"gpu": "1", "UUID": "GPU-ZOMBIE", "node": "node-a", "pod": "stuck-job", "namespace": "team-a"},
		{"gpu": "0", "UUID": "GPU-BUSY", "node": "node-b", "pod": "train", "namespace": "team-b"},
	}
	avgValues := []float64{0, 2, 95}
	usedValues := []float64{0, 4096, 2048}

	makeVector := func(name string, values []float64) model.Vector {
		samples := make([]*model.Sample, 0, len(avgLabels))
		for i, labels := range avgLabels {
			merged := model.LabelSet{"__name__": model.LabelValue(name)}
			for k, v := range labels {
				merged[k] = v
			}
			samples = append(samples, gpuSample(merged, values[i]))
		}
		return gpuVector(samples...)
	}

	api := newGPUFakePromAPI()
	api.queryResponses[dcgmUtilMetric] = makeVector(dcgmUtilMetric, []float64{1, 1, 90})
	api.queryResponses[avgOverTimeQuery(dcgmUtilMetric, "1h")] = makeVector(dcgmUtilMetric, avgValues)
	api.queryResponses[dcgmFBUsedMetric] = makeVector(dcgmFBUsedMetric, usedValues)
	client := &Client{client: api}

	report, err := client.GetIdleGPUCandidates(context.Background(), "1h", 5)
	if err != nil {
		t.Fatalf("GetIdleGPUCandidates() error = %v", err)
	}
	if !report.Available {
		t.Fatalf("GetIdleGPUCandidates() available = false, want true")
	}
	if report.UtilThresholdPct != 5 {
		t.Fatalf("GetIdleGPUCandidates() threshold = %v, want 5", report.UtilThresholdPct)
	}
	if len(report.Candidates) != 2 {
		t.Fatalf("GetIdleGPUCandidates() candidates = %#v, want 2", report.Candidates)
	}

	// Sorted by reason: fully_idle before zombie_alloc.
	if report.Candidates[0].Reason != GPUWasteReasonFullyIdle || report.Candidates[0].Card.UUID != "GPU-IDLE" {
		t.Fatalf("GetIdleGPUCandidates() first candidate = %#v, want fully_idle GPU-IDLE", report.Candidates[0])
	}
	if report.Candidates[0].Detail == "" || report.Candidates[0].Recommendation == "" {
		t.Fatalf("GetIdleGPUCandidates() fully_idle candidate missing detail/recommendation: %#v", report.Candidates[0])
	}
	if report.Candidates[1].Reason != GPUWasteReasonZombieAlloc || report.Candidates[1].Card.UUID != "GPU-ZOMBIE" {
		t.Fatalf("GetIdleGPUCandidates() second candidate = %#v, want zombie_alloc GPU-ZOMBIE", report.Candidates[1])
	}
	if report.Candidates[1].Card.MemUsedMiB != 4096 {
		t.Fatalf("GetIdleGPUCandidates() zombie candidate memory = %#v", report.Candidates[1].Card)
	}

	// Threshold clamping: negative and >100 are bounded to [0,100].
	clamped, err := client.GetIdleGPUCandidates(context.Background(), "1h", 150)
	if err != nil {
		t.Fatalf("GetIdleGPUCandidates(150) error = %v", err)
	}
	if clamped.UtilThresholdPct != 100 || len(clamped.Candidates) != 3 {
		t.Fatalf("GetIdleGPUCandidates(150) = threshold %v candidates %d, want 100 and 3", clamped.UtilThresholdPct, len(clamped.Candidates))
	}

	zero, err := client.GetIdleGPUCandidates(context.Background(), "1h", -5)
	if err != nil {
		t.Fatalf("GetIdleGPUCandidates(-5) error = %v", err)
	}
	if zero.UtilThresholdPct != 0 || len(zero.Candidates) != 1 || zero.Candidates[0].Card.UUID != "GPU-IDLE" {
		t.Fatalf("GetIdleGPUCandidates(-5) = threshold %v candidates %#v, want 0 and only GPU-IDLE", zero.UtilThresholdPct, zero.Candidates)
	}

	// Without DCGM data the report degrades gracefully.
	empty := &Client{client: newGPUFakePromAPI()}
	noData, err := empty.GetIdleGPUCandidates(context.Background(), "1h", 5)
	if err != nil {
		t.Fatalf("GetIdleGPUCandidates(no dcgm) error = %v, want nil", err)
	}
	if noData.Available || len(noData.Candidates) != 0 {
		t.Fatalf("GetIdleGPUCandidates(no dcgm) = %#v, want unavailable and empty", noData)
	}
}

func TestGetInferenceMetrics(t *testing.T) {
	api := newGPUFakePromAPI()
	api.queryResponses[infRunningVllm] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infRunningVllm, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 4),
		gpuSample(model.LabelSet{"__name__": infRunningVllm, "pod": "vllm-b", "namespace": "team-a", "model_name": "llama"}, 0),
	)
	api.queryResponses[infWaitingVllm] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infWaitingVllm, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 2),
		gpuSample(model.LabelSet{"__name__": infWaitingVllm, "pod": "vllm-b", "namespace": "team-a", "model_name": "llama"}, 1),
	)
	api.queryResponses[infCacheVllmGPU] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infCacheVllmGPU, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 0.8),
		gpuSample(model.LabelSet{"__name__": infCacheVllmGPU, "pod": "vllm-b", "namespace": "team-a", "model_name": "llama"}, 0.5),
	)
	// Alternative vLLM cache metric must not overwrite the primary one.
	api.queryResponses[infCacheVllmKV] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infCacheVllmKV, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 0.99),
	)
	api.queryResponses[infPromptTPSVllm] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infPromptTPSVllm, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 100),
	)
	api.queryResponses[infGenTPSVllm] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infGenTPSVllm, "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 50),
		gpuSample(model.LabelSet{"__name__": infGenTPSVllm, "pod": "vllm-b", "namespace": "team-a", "model_name": "llama"}, 30),
	)
	api.queryResponses[histogramMeanQuery(infTTFTVllm, "1h")] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infTTFTVllm + "_sum", "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 0.25),
	)
	api.queryResponses[histogramMeanQuery(infTPOTVllm, "1h")] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infTPOTVllm + "_sum", "pod": "vllm-a", "namespace": "team-a", "model_name": "qwen"}, 0.02),
	)
	api.queryResponses[infRunningSGLang] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infRunningSGLang, "pod": "sg-c", "namespace": "team-c"}, 1),
	)
	api.queryResponses[infCacheSGLang] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infCacheSGLang, "pod": "sg-c", "namespace": "team-c"}, 0.9),
	)
	api.queryResponses[infGenTPSSGLang] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infGenTPSSGLang, "pod": "sg-c", "namespace": "team-c"}, 70),
	)
	client := &Client{client: api}

	got, err := client.GetInferenceMetrics(context.Background(), "1h")
	if err != nil {
		t.Fatalf("GetInferenceMetrics() error = %v", err)
	}
	if !got.Available {
		t.Fatalf("GetInferenceMetrics() available = false, want true")
	}
	if len(got.Warnings) != 0 {
		t.Fatalf("GetInferenceMetrics() warnings = %v, want none", got.Warnings)
	}
	if len(got.Services) != 3 {
		t.Fatalf("GetInferenceMetrics() services = %#v, want 3", got.Services)
	}

	byPod := map[string]InferenceServiceMetric{}
	for _, svc := range got.Services {
		byPod[svc.Pod] = svc
	}

	vllmA, ok := byPod["vllm-a"]
	if !ok {
		t.Fatalf("GetInferenceMetrics() missing pod vllm-a in %v", got.Services)
	}
	if vllmA.Engine != engineVLLM || vllmA.Model != "qwen" || vllmA.Namespace != "team-a" {
		t.Fatalf("GetInferenceMetrics() vllm-a identity = %#v", vllmA)
	}
	if vllmA.RunningRequests != 4 || vllmA.WaitingRequests != 2 {
		t.Fatalf("GetInferenceMetrics() vllm-a queue = %#v", vllmA)
	}
	if vllmA.KVCacheUsagePct != 80 {
		t.Fatalf("GetInferenceMetrics() vllm-a cache = %v, want 80", vllmA.KVCacheUsagePct)
	}
	if vllmA.PromptThroughputTPS != 100 || vllmA.GenerationThroughputTPS != 50 {
		t.Fatalf("GetInferenceMetrics() vllm-a throughput = %#v", vllmA)
	}
	if !vllmA.HasTTFT || vllmA.TTFTSeconds != 0.25 || !vllmA.HasTPOT || vllmA.TPOTSeconds != 0.02 {
		t.Fatalf("GetInferenceMetrics() vllm-a latency = %#v", vllmA)
	}

	vllmB, ok := byPod["vllm-b"]
	if !ok {
		t.Fatalf("GetInferenceMetrics() missing pod vllm-b in %v", got.Services)
	}
	if vllmB.KVCacheUsagePct != 50 || vllmB.HasTTFT || vllmB.HasTPOT {
		t.Fatalf("GetInferenceMetrics() vllm-b = %#v, want cache 50 without TTFT/TPOT", vllmB)
	}

	sgC, ok := byPod["sg-c"]
	if !ok {
		t.Fatalf("GetInferenceMetrics() missing pod sg-c in %v", got.Services)
	}
	if sgC.Engine != engineSGLang || sgC.RunningRequests != 1 || sgC.KVCacheUsagePct != 90 || sgC.GenerationThroughputTPS != 70 {
		t.Fatalf("GetInferenceMetrics() sg-c = %#v", sgC)
	}
}

func TestGetInferenceMetricsGracefulDegradation(t *testing.T) {
	api := newGPUFakePromAPI()
	client := &Client{client: api}

	got, err := client.GetInferenceMetrics(context.Background(), "6h")
	if err != nil {
		t.Fatalf("GetInferenceMetrics() error = %v, want nil", err)
	}
	if got.Available {
		t.Fatalf("GetInferenceMetrics() available = true, want false")
	}
	if len(got.Services) != 0 {
		t.Fatalf("GetInferenceMetrics() services = %v, want empty", got.Services)
	}
	if got.Window != "6h" {
		t.Fatalf("GetInferenceMetrics() window = %q, want 6h", got.Window)
	}

	// A partial failure (one query errors) still keeps the rest of the data.
	api2 := newGPUFakePromAPI()
	api2.queryErrors[infRunningVllm] = fmt.Errorf("server error")
	api2.queryResponses[infWaitingVllm] = gpuVector(
		gpuSample(model.LabelSet{"__name__": infWaitingVllm, "pod": "vllm-a", "namespace": "team-a"}, 3),
	)
	client2 := &Client{client: api2}
	partial, err := client2.GetInferenceMetrics(context.Background(), "1h")
	if err != nil {
		t.Fatalf("GetInferenceMetrics(partial) error = %v, want nil", err)
	}
	if !partial.Available || len(partial.Services) != 1 || partial.Services[0].WaitingRequests != 3 {
		t.Fatalf("GetInferenceMetrics(partial) = %#v", partial)
	}
	if len(partial.Warnings) != 1 {
		t.Fatalf("GetInferenceMetrics(partial) warnings = %v, want 1", partial.Warnings)
	}
}

func TestGPUWindowValidation(t *testing.T) {
	client := &Client{client: newGPUFakePromAPI()}
	bad := []string{"1h; drop table series", "30s", "1y", "../etc/passwd", "1h]"}

	for _, window := range bad {
		fleet, err := client.GetDCGMCardMetrics(context.Background(), window)
		if err == nil || !strings.Contains(err.Error(), "unsupported window") {
			t.Fatalf("GetDCGMCardMetrics(%q) error = %v, want unsupported window", window, err)
		}
		if fleet != nil {
			t.Fatalf("GetDCGMCardMetrics(%q) = %#v, want nil", window, fleet)
		}
		if _, err := client.GetIdleGPUCandidates(context.Background(), window, 5); err == nil || !strings.Contains(err.Error(), "unsupported window") {
			t.Fatalf("GetIdleGPUCandidates(%q) error = %v, want unsupported window", window, err)
		}
		if _, err := client.GetInferenceMetrics(context.Background(), window); err == nil || !strings.Contains(err.Error(), "unsupported window") {
			t.Fatalf("GetInferenceMetrics(%q) error = %v, want unsupported window", window, err)
		}
	}
	if len(client.client.(*gpuFakePromAPI).calls) != 0 {
		t.Fatalf("rejected windows issued %d queries, want 0", len(client.client.(*gpuFakePromAPI).calls))
	}

	// Empty window falls back to the default without error.
	api := newGPUFakePromAPI()
	api.queryResponses[dcgmUtilMetric] = gpuVector(gpuSample(model.LabelSet{"gpu": "0", "UUID": "GPU-AAA", "node": "node-a"}, 1))
	api.queryResponses[avgOverTimeQuery(dcgmUtilMetric, defaultGPUWindow)] = gpuVector(gpuSample(model.LabelSet{"gpu": "0", "UUID": "GPU-AAA", "node": "node-a"}, 2))
	def := &Client{client: api}
	fleet, err := def.GetDCGMCardMetrics(context.Background(), "")
	if err != nil {
		t.Fatalf(`GetDCGMCardMetrics("") error = %v`, err)
	}
	if !fleet.Available || len(fleet.Cards) != 1 || fleet.Cards[0].UtilAvg != 2 {
		t.Fatalf(`GetDCGMCardMetrics("") = %#v`, fleet)
	}
	for _, query := range api.calls {
		if strings.Contains(query, "avg_over_time") && !strings.Contains(query, "["+defaultGPUWindow+"]") {
			t.Fatalf(`GetDCGMCardMetrics("") query %q must use default window`, query)
		}
	}
}
