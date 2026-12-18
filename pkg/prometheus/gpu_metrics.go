package prometheus

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"sort"
	"strings"
	"time"

	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

// GPU & inference metric names (DCGM exporter, vLLM, SGLang). All queries built
// from these constants are best-effort: missing series return empty vectors and
// the caller gets Available=false rather than an error.
const (
	dcgmUtilMetric   = "DCGM_FI_DEV_GPU_UTIL"
	dcgmFBUsedMetric = "DCGM_FI_DEV_FB_USED"
	dcgmFBFreeMetric = "DCGM_FI_DEV_FB_FREE"
	dcgmTempMetric   = "DCGM_FI_DEV_GPU_TEMP"
	dcgmPowerMetric  = "DCGM_FI_DEV_POWER_USAGE"
	dcgmXIDMetric    = "DCGM_FI_DEV_XID_ERRORS"

	infRunningVllm   = "vllm:num_requests_running"
	infWaitingVllm   = "vllm:num_requests_waiting"
	infCacheVllmGPU  = "vllm:gpu_cache_usage_perc"
	infCacheVllmKV   = "vllm:kv_cache_usage_perc"
	infPromptTPSVllm = "vllm:avg_prompt_throughput_toks_per_s"
	infGenTPSVllm    = "vllm:avg_generation_throughput_toks_per_s"
	infTTFTVllm      = "vllm:time_to_first_token_seconds"
	infTPOTVllm      = "vllm:time_per_output_token_seconds"

	infRunningSGLang = "sglang:num_running_reqs"
	infWaitingSGLang = "sglang:num_waiting_reqs"
	infCacheSGLang   = "sglang:token_usage"
	infGenTPSSGLang  = "sglang:gen_throughput"
	infTTFTSGLang    = "sglang:time_to_first_token_seconds"
	infTPOTSGLang    = "sglang:time_per_output_token_seconds"

	engineVLLM   = "vllm"
	engineSGLang = "sglang"
	engineMixed  = "mixed"
)

// Waste candidate reasons reported by GetIdleGPUCandidates.
const (
	// GPUWasteReasonFullyIdle: no framebuffer allocated and SM utilization below
	// threshold for the whole window — the card is completely idle.
	GPUWasteReasonFullyIdle = "fully_idle"
	// GPUWasteReasonZombieAlloc: framebuffer is allocated by a workload but SM
	// utilization stays below the threshold — a "zombie" holding the card.
	GPUWasteReasonZombieAlloc = "zombie_alloc"
)

// gpuFullyIdleMemLimitMiB: FB_USED below this is treated as "nothing scheduled";
// a real CUDA context typically allocates far more, while driver/ECC overhead
// stays under it.
const gpuFullyIdleMemLimitMiB = 256.0

// defaultGPUWindow is used when callers pass an empty window.
const defaultGPUWindow = "1h"

// resolveGPUWindow whitelists window tokens before they are ever interpolated
// into PromQL, so untrusted input cannot inject expressions.
func resolveGPUWindow(window string) (string, error) {
	if window == "" {
		return defaultGPUWindow, nil
	}
	switch window {
	case "5m", "15m", "30m", "1h", "3h", "6h", "12h", "24h", "2d", "7d":
		return window, nil
	}
	return "", fmt.Errorf("unsupported window %q: must be one of 5m, 15m, 30m, 1h, 3h, 6h, 12h, 24h, 2d, 7d", window)
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func avgOverTimeQuery(metric, window string) string { //nolint:unparam // generic PromQL fragment helper
	return fmt.Sprintf("avg_over_time(%s[%s])", metric, window)
}

// histogramMeanQuery returns the per-series window rate of a histogram's mean
// (e.g. vLLM latency histograms expose only _sum/_count).
func histogramMeanQuery(base, window string) string {
	return fmt.Sprintf("rate(%s_sum[%s]) / rate(%s_count[%s])", base, window, base, window)
}

// GPUDCGMCardMetric is one GPU card merged across DCGM exporter series.
// Numeric fields default to 0 when the corresponding metric is unavailable;
// HasUtilAvg distinguishes "no window average data" from a true 0% average.
type GPUDCGMCardMetric struct {
	Node        string  `json:"node"`
	GPU         string  `json:"gpu"`
	UUID        string  `json:"uuid,omitempty"`
	Device      string  `json:"device,omitempty"`
	Model       string  `json:"model,omitempty"`
	Pod         string  `json:"pod,omitempty"`
	Namespace   string  `json:"namespace,omitempty"`
	UtilInstant float64 `json:"utilInstant"`
	UtilAvg     float64 `json:"utilAvg"`
	HasUtilAvg  bool    `json:"hasUtilAvg"`
	MemUsedMiB  float64 `json:"memUsedMiB"`
	MemFreeMiB  float64 `json:"memFreeMiB"`
	MemTotalMiB float64 `json:"memTotalMiB"`
	TempCelsius float64 `json:"tempCelsius"`
	PowerWatts  float64 `json:"powerWatts"`
	XIDErrors   float64 `json:"xidErrors"`
}

// GPUFleetMetrics aggregates DCGM card metrics across the cluster.
// Available is false when no DCGM metrics could be collected; Cards is then an
// empty slice and Warnings explains what failed.
type GPUFleetMetrics struct {
	Available bool                `json:"available"`
	Window    string              `json:"window"`
	Cards     []GPUDCGMCardMetric `json:"cards"`
	Warnings  []string            `json:"warnings,omitempty"`
}

// GPUWasteCandidate is a GPU card flagged as wasted compute with a structured
// reason and a suggested remediation.
type GPUWasteCandidate struct {
	Card           GPUDCGMCardMetric `json:"card"`
	Reason         string            `json:"reason"`
	Detail         string            `json:"detail"`
	Recommendation string            `json:"recommendation"`
}

// GPUWasteReport is the result of GetIdleGPUCandidates.
type GPUWasteReport struct {
	Available        bool                `json:"available"`
	Window           string              `json:"window"`
	UtilThresholdPct float64             `json:"utilThresholdPct"`
	Candidates       []GPUWasteCandidate `json:"candidates"`
	Warnings         []string            `json:"warnings,omitempty"`
}

// InferenceServiceMetric is a per-pod inference workload snapshot merged from
// vLLM/SGLang metrics. TTFT/TPOT are window-averaged histogram means; HasTTFT /
// HasTPOT report whether those series existed.
type InferenceServiceMetric struct {
	Namespace               string  `json:"namespace,omitempty"`
	Pod                     string  `json:"pod,omitempty"`
	Model                   string  `json:"model,omitempty"`
	Engine                  string  `json:"engine,omitempty"`
	RunningRequests         float64 `json:"runningRequests"`
	WaitingRequests         float64 `json:"waitingRequests"`
	KVCacheUsagePct         float64 `json:"kvCacheUsagePct"`
	PromptThroughputTPS     float64 `json:"promptThroughputTps"`
	GenerationThroughputTPS float64 `json:"generationThroughputTps"`
	TTFTSeconds             float64 `json:"ttftSeconds"`
	HasTTFT                 bool    `json:"hasTTFT"`
	TPOTSeconds             float64 `json:"tpotSeconds"`
	HasTPOT                 bool    `json:"hasTPOT"`
}

// InferenceMetrics aggregates inference service snapshots.
// Available is false when the cluster exposes no vLLM/SGLang metrics.
type InferenceMetrics struct {
	Available bool                     `json:"available"`
	Window    string                   `json:"window"`
	Services  []InferenceServiceMetric `json:"services"`
	Warnings  []string                 `json:"warnings,omitempty"`
}

// firstLabel returns the first non-empty label among keys (DCGM exporters use
// inconsistent label names across versions and scrape setups).
func firstLabel(m model.Metric, keys ...string) string {
	for _, k := range keys {
		if v := string(m[model.LabelName(k)]); v != "" {
			return v
		}
	}
	return ""
}

func gpuNodeLabel(m model.Metric) string {
	return firstLabel(m, "node", "hostname", "Hostname", "kubernetes_node", "kubernetes_io_hostname", "instance")
}

func gpuIDLabel(m model.Metric) string {
	return firstLabel(m, "gpu", "GPUID", "gpu_id", "gpu_index", "device")
}

func gpuUUIDLabel(m model.Metric) string {
	return firstLabel(m, "UUID", "uuid", "gpu_uuid")
}

func gpuPodLabel(m model.Metric) string {
	return firstLabel(m, "pod", "exported_pod", "podname", "pod_name")
}

func gpuNamespaceLabel(m model.Metric) string {
	return firstLabel(m, "namespace", "exported_namespace")
}

// gpuCardKey merges DCGM series for the same physical card: by UUID when
// present, otherwise by node + gpu index.
func gpuCardKey(m model.Metric) (string, GPUDCGMCardMetric) {
	uuid := gpuUUIDLabel(m)
	node := gpuNodeLabel(m)
	gpu := gpuIDLabel(m)
	key := "id:" + node + "/" + gpu
	if uuid != "" {
		key = "uuid:" + uuid
	}
	base := GPUDCGMCardMetric{
		Node:      node,
		GPU:       gpu,
		UUID:      uuid,
		Device:    firstLabel(m, "device"),
		Model:     firstLabel(m, "modelName", "model_name", "GPU_PRODUCT_NAME"),
		Pod:       gpuPodLabel(m),
		Namespace: gpuNamespaceLabel(m),
	}
	return key, base
}

func sampleValue(v model.SampleValue) (float64, bool) {
	f := float64(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// isTransportError reports whether err looks like a connection-level failure
// rather than a Prometheus-side (query/parse) error.
func isTransportError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *v1.Error
	if errors.As(err, &apiErr) {
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// applyInstantQuery runs a best-effort instant query and feeds each sample to
// fn. It returns false when the context is canceled and the caller should stop
// issuing further queries. Missing series (empty vector) are not errors.
func (c *Client) applyInstantQuery(ctx context.Context, query string, warnings *[]string, fn func(sample *model.Sample)) bool {
	result, _, err := c.client.Query(ctx, query, time.Now())
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			*warnings = append(*warnings, fmt.Sprintf("query %q canceled: %v", query, err))
			return false
		}
		if isTransportError(err) {
			*warnings = append(*warnings, fmt.Sprintf("prometheus unreachable for %q: %v", query, err))
		} else {
			*warnings = append(*warnings, fmt.Sprintf("query %q failed: %v", query, err))
		}
		return true
	}
	vector, ok := result.(model.Vector)
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("query %q: unexpected result type %s", query, result.Type()))
		return true
	}
	for _, sample := range vector {
		fn(sample)
	}
	return true
}

// dcgmCardAccum accumulates values for one card plus which optional series were seen.
type dcgmCardAccum struct {
	card     GPUDCGMCardMetric
	freeSeen bool
}

// GetDCGMCardMetrics collects per-GPU-card DCGM metrics (utilization, frame
// buffer, temperature, power, XID errors) with an instant snapshot and a window
// average of SM utilization. It is best-effort: a cluster without DCGM metrics
// returns Available=false with an empty card list instead of an error, and a
// single failing series only contributes a warning.
func (c *Client) GetDCGMCardMetrics(ctx context.Context, window string) (*GPUFleetMetrics, error) {
	w, err := resolveGPUWindow(window)
	if err != nil {
		return nil, err
	}

	warnings := []string{}
	cards := map[string]*dcgmCardAccum{}
	aborted := false

	ensure := func(m model.Metric) *dcgmCardAccum {
		key, base := gpuCardKey(m)
		if acc, ok := cards[key]; ok {
			return acc
		}
		acc := &dcgmCardAccum{card: base}
		cards[key] = acc
		return acc
	}
	run := func(query string, fn func(acc *dcgmCardAccum, v float64)) {
		if aborted {
			return
		}
		if !c.applyInstantQuery(ctx, query, &warnings, func(sample *model.Sample) {
			v, ok := sampleValue(sample.Value)
			if !ok {
				return
			}
			fn(ensure(sample.Metric), v)
		}) {
			aborted = true
		}
	}

	run(dcgmUtilMetric, func(acc *dcgmCardAccum, v float64) { acc.card.UtilInstant = v })
	run(avgOverTimeQuery(dcgmUtilMetric, w), func(acc *dcgmCardAccum, v float64) {
		acc.card.UtilAvg = v
		acc.card.HasUtilAvg = true
	})
	run(dcgmFBUsedMetric, func(acc *dcgmCardAccum, v float64) { acc.card.MemUsedMiB = v })
	run(dcgmFBFreeMetric, func(acc *dcgmCardAccum, v float64) {
		acc.card.MemFreeMiB = v
		acc.freeSeen = true
	})
	run(dcgmTempMetric, func(acc *dcgmCardAccum, v float64) { acc.card.TempCelsius = v })
	run(dcgmPowerMetric, func(acc *dcgmCardAccum, v float64) { acc.card.PowerWatts = v })
	run(dcgmXIDMetric, func(acc *dcgmCardAccum, v float64) { acc.card.XIDErrors = v })

	if aborted {
		return &GPUFleetMetrics{
			Window:   w,
			Cards:    []GPUDCGMCardMetric{},
			Warnings: warnings,
		}, nil
	}

	cardList := make([]GPUDCGMCardMetric, 0, len(cards))
	for _, acc := range cards {
		if acc.freeSeen {
			acc.card.MemTotalMiB = acc.card.MemUsedMiB + acc.card.MemFreeMiB
		}
		cardList = append(cardList, acc.card)
	}
	sort.Slice(cardList, func(i, j int) bool {
		if cardList[i].Node != cardList[j].Node {
			return cardList[i].Node < cardList[j].Node
		}
		return cardList[i].GPU < cardList[j].GPU
	})

	return &GPUFleetMetrics{
		Available: len(cardList) > 0,
		Window:    w,
		Cards:     cardList,
		Warnings:  warnings,
	}, nil
}

// GetIdleGPUCandidates flags GPU cards as wasted compute when their window
// average SM utilization is at or below utilThreshold (clamped to [0,100]):
// fully idle when no framebuffer is allocated, zombie_alloc when memory is held
// by a workload that never computes. Requires DCGM data; otherwise Available=false.
func (c *Client) GetIdleGPUCandidates(ctx context.Context, window string, utilThreshold float64) (*GPUWasteReport, error) {
	w, err := resolveGPUWindow(window)
	if err != nil {
		return nil, err
	}
	utilThreshold = clampPercent(utilThreshold)

	fleet, err := c.GetDCGMCardMetrics(ctx, w)
	if err != nil {
		return nil, err
	}

	report := &GPUWasteReport{
		Available:        fleet.Available,
		Window:           w,
		UtilThresholdPct: utilThreshold,
		Candidates:       []GPUWasteCandidate{},
		Warnings:         fleet.Warnings,
	}
	if !fleet.Available {
		return report, nil
	}

	for _, card := range fleet.Cards {
		if !card.HasUtilAvg || card.UtilAvg > utilThreshold {
			continue
		}
		candidate := GPUWasteCandidate{Card: card}
		if card.MemUsedMiB <= gpuFullyIdleMemLimitMiB {
			candidate.Reason = GPUWasteReasonFullyIdle
			candidate.Detail = fmt.Sprintf("avg SM utilization %.1f%% <= %.1f%% over %s with only %.0f MiB framebuffer used", card.UtilAvg, utilThreshold, w, card.MemUsedMiB)
			candidate.Recommendation = "No workload is using this GPU; remove it from the pool, descale the node, or schedule pending GPU jobs on it."
		} else {
			candidate.Reason = GPUWasteReasonZombieAlloc
			candidate.Detail = fmt.Sprintf("avg SM utilization %.1f%% <= %.1f%% over %s while %.0f MiB framebuffer is allocated", card.UtilAvg, utilThreshold, w, card.MemUsedMiB)
			candidate.Recommendation = "A workload holds GPU memory without computing; restart or scale it down, or investigate the stalled process."
		}
		report.Candidates = append(report.Candidates, candidate)
	}

	sort.Slice(report.Candidates, func(i, j int) bool {
		if report.Candidates[i].Reason != report.Candidates[j].Reason {
			return report.Candidates[i].Reason < report.Candidates[j].Reason
		}
		if report.Candidates[i].Card.Node != report.Candidates[j].Card.Node {
			return report.Candidates[i].Card.Node < report.Candidates[j].Card.Node
		}
		return report.Candidates[i].Card.GPU < report.Candidates[j].Card.GPU
	})

	return report, nil
}

// inferenceServiceAccum accumulates one inference service plus engine hit counts.
type inferenceServiceAccum struct {
	metric     InferenceServiceMetric
	cacheSet   bool
	vllmHits   int
	sglangHits int
}

// GetInferenceMetrics collects best-effort vLLM/SGLang serving metrics (queue
// depth, KV cache usage, throughput, TTFT/TPOT window means). A cluster without
// such exporters returns Available=false with an empty service list; individual
// missing series are silently skipped.
func (c *Client) GetInferenceMetrics(ctx context.Context, window string) (*InferenceMetrics, error) {
	w, err := resolveGPUWindow(window)
	if err != nil {
		return nil, err
	}

	warnings := []string{}
	services := map[string]*inferenceServiceAccum{}
	aborted := false

	ensure := func(m model.Metric) *inferenceServiceAccum {
		namespace := gpuNamespaceLabel(m)
		pod := gpuPodLabel(m)
		if pod == "" {
			pod = string(m[model.LabelName("instance")])
		}
		modelName := firstLabel(m, "model_name", "model")
		key := strings.Join([]string{namespace, pod, modelName}, "/")
		if acc, ok := services[key]; ok {
			return acc
		}
		acc := &inferenceServiceAccum{
			metric: InferenceServiceMetric{
				Namespace: namespace,
				Pod:       pod,
				Model:     modelName,
			},
		}
		services[key] = acc
		return acc
	}
	run := func(query string, engine string, fn func(acc *inferenceServiceAccum, v float64)) {
		if aborted {
			return
		}
		if !c.applyInstantQuery(ctx, query, &warnings, func(sample *model.Sample) {
			v, ok := sampleValue(sample.Value)
			if !ok {
				return
			}
			acc := ensure(sample.Metric)
			switch engine {
			case engineVLLM:
				acc.vllmHits++
			case engineSGLang:
				acc.sglangHits++
			}
			fn(acc, v)
		}) {
			aborted = true
		}
	}
	run(infRunningVllm, engineVLLM, func(acc *inferenceServiceAccum, v float64) { acc.metric.RunningRequests = v })
	run(infWaitingVllm, engineVLLM, func(acc *inferenceServiceAccum, v float64) { acc.metric.WaitingRequests = v })
	run(infCacheVllmGPU, engineVLLM, setCache)
	run(infCacheVllmKV, engineVLLM, setCache)
	run(infPromptTPSVllm, engineVLLM, func(acc *inferenceServiceAccum, v float64) { acc.metric.PromptThroughputTPS = v })
	run(infGenTPSVllm, engineVLLM, func(acc *inferenceServiceAccum, v float64) { acc.metric.GenerationThroughputTPS = v })
	run(histogramMeanQuery(infTTFTVllm, w), engineVLLM, setTTFT)
	run(infTTFTVllm, engineVLLM, setTTFT)
	run(histogramMeanQuery(infTPOTVllm, w), engineVLLM, setTPOT)
	run(infTPOTVllm, engineVLLM, setTPOT)

	run(infRunningSGLang, engineSGLang, func(acc *inferenceServiceAccum, v float64) { acc.metric.RunningRequests = v })
	run(infWaitingSGLang, engineSGLang, func(acc *inferenceServiceAccum, v float64) { acc.metric.WaitingRequests = v })
	run(infCacheSGLang, engineSGLang, setCache)
	run(infGenTPSSGLang, engineSGLang, func(acc *inferenceServiceAccum, v float64) { acc.metric.GenerationThroughputTPS = v })
	run(infTTFTSGLang, engineSGLang, setTTFT)
	run(infTPOTSGLang, engineSGLang, setTPOT)

	if aborted {
		return &InferenceMetrics{
			Window:   w,
			Services: []InferenceServiceMetric{},
			Warnings: warnings,
		}, nil
	}

	list := make([]InferenceServiceMetric, 0, len(services))
	for _, acc := range services {
		switch {
		case acc.vllmHits > 0 && acc.sglangHits > 0:
			acc.metric.Engine = engineMixed
		case acc.vllmHits > 0:
			acc.metric.Engine = engineVLLM
		case acc.sglangHits > 0:
			acc.metric.Engine = engineSGLang
		}
		list = append(list, acc.metric)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Namespace != list[j].Namespace {
			return list[i].Namespace < list[j].Namespace
		}
		if list[i].Pod != list[j].Pod {
			return list[i].Pod < list[j].Pod
		}
		return list[i].Model < list[j].Model
	})

	return &InferenceMetrics{
		Available: len(list) > 0,
		Window:    w,
		Services:  list,
		Warnings:  warnings,
	}, nil
}

// setCache stores KV cache usage as a percent. vLLM/SGLang expose fractions
// (0..1); values already above 1 are assumed to be percents.
func setCache(acc *inferenceServiceAccum, v float64) {
	if acc.cacheSet {
		return
	}
	if v <= 1 {
		v *= 100
	}
	acc.metric.KVCacheUsagePct = clampPercent(v)
	acc.cacheSet = true
}

func setTTFT(acc *inferenceServiceAccum, v float64) {
	if acc.metric.HasTTFT {
		return
	}
	acc.metric.TTFTSeconds = v
	acc.metric.HasTTFT = true
}

func setTPOT(acc *inferenceServiceAccum, v float64) {
	if acc.metric.HasTPOT {
		return
	}
	acc.metric.TPOTSeconds = v
	acc.metric.HasTPOT = true
}

// gpuNodeNamePattern is the strict Kubernetes node name shape. Anything else
// is rejected before the value can ever reach PromQL.
var gpuNodeNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)

// GPUHistorySeries is the DCGM trend response of GET /gpu/history: windowed
// SM utilization, framebuffer usage percent, temperature and total power for
// the whole fleet or one node. Every series is best-effort — a metric the
// cluster does not expose comes back as an empty slice, never an error.
// Available is true when at least one series has points.
type GPUHistorySeries struct {
	Available    bool             `json:"available"`
	Window       string           `json:"window"`
	Node         string           `json:"node,omitempty"`
	UtilSeries   []UsageDataPoint `json:"utilSeries"`
	MemPctSeries []UsageDataPoint `json:"memPctSeries"`
	TempSeries   []UsageDataPoint `json:"tempSeries"`
	PowerSeries  []UsageDataPoint `json:"powerSeries"`
	Warnings     []string         `json:"warnings,omitempty"`
}

// gpuHistoryRange maps a whitelisted window onto a range-query span and step.
func gpuHistoryRange(window string) (time.Duration, time.Duration) {
	switch window {
	case "5m":
		return 5 * time.Minute, 30 * time.Second
	case "15m":
		return 15 * time.Minute, time.Minute
	case "30m":
		return 30 * time.Minute, time.Minute
	case "1h":
		return time.Hour, 2 * time.Minute
	case "3h":
		return 3 * time.Hour, 5 * time.Minute
	case "6h":
		return 6 * time.Hour, 5 * time.Minute
	case "12h":
		return 12 * time.Hour, 10 * time.Minute
	case "24h":
		return 24 * time.Hour, 30 * time.Minute
	case "2d":
		return 48 * time.Hour, time.Hour
	default: // 7d
		return 7 * 24 * time.Hour, time.Hour
	}
}

// gpuNodeFilter builds the node-scoped PromQL fragment. dcgm-exporter setups
// disagree on the node label (Hostname vs node vs instance), so every
// candidate label becomes one aggregated branch; the aggregators drop all
// labels, so `or` collapses the branches into a single series. node has
// already passed the strict name pattern, so quoting it is injection-safe.
func gpuNodeFilter(metric, node, op string) string {
	if node == "" {
		return fmt.Sprintf("%s(%s)", op, metric)
	}
	branches := make([]string, 0, 3)
	for _, label := range []string{"Hostname", "node", "instance"} {
		branches = append(branches, fmt.Sprintf("%s(%s{%s=%q})", op, metric, label, node))
	}
	return strings.Join(branches, " or ")
}

// GetGPUHistory returns windowed DCGM trends — average SM utilization,
// framebuffer usage percent, temperature and total power — for the whole fleet
// or one node. window reuses the shared whitelist; a non-empty node must match
// the strict Kubernetes node name pattern, so untrusted input can never reach
// PromQL. Missing series come back as empty slices, not errors.
func (c *Client) GetGPUHistory(ctx context.Context, window, node string) (*GPUHistorySeries, error) {
	w, err := resolveGPUWindow(window)
	if err != nil {
		return nil, err
	}
	if node != "" && !gpuNodeNamePattern.MatchString(node) {
		return nil, fmt.Errorf("invalid node name %q: must match ^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$", node)
	}

	span, step := gpuHistoryRange(w)
	end := time.Now().Truncate(step)
	start := end.Add(-span)

	series := &GPUHistorySeries{
		Window:       w,
		Node:         node,
		UtilSeries:   []UsageDataPoint{},
		MemPctSeries: []UsageDataPoint{},
		TempSeries:   []UsageDataPoint{},
		PowerSeries:  []UsageDataPoint{},
		Warnings:     []string{},
	}
	series.UtilSeries = c.gpuHistoryRangeQuery(ctx, gpuNodeFilter(dcgmUtilMetric, node, "avg"), start, end, step, &series.Warnings)
	series.TempSeries = c.gpuHistoryRangeQuery(ctx, gpuNodeFilter(dcgmTempMetric, node, "avg"), start, end, step, &series.Warnings)
	series.PowerSeries = c.gpuHistoryRangeQuery(ctx, gpuNodeFilter(dcgmPowerMetric, node, "sum"), start, end, step, &series.Warnings)
	used := c.gpuHistoryRangeQuery(ctx, gpuNodeFilter(dcgmFBUsedMetric, node, "avg"), start, end, step, &series.Warnings)
	free := c.gpuHistoryRangeQuery(ctx, gpuNodeFilter(dcgmFBFreeMetric, node, "avg"), start, end, step, &series.Warnings)
	series.MemPctSeries = memPctFromUsedFree(used, free)

	series.Available = len(series.UtilSeries) > 0 || len(series.MemPctSeries) > 0 ||
		len(series.TempSeries) > 0 || len(series.PowerSeries) > 0
	if len(series.Warnings) == 0 {
		series.Warnings = nil
	}
	return series, nil
}

// gpuHistoryRangeQuery runs one best-effort range query; an error degrades
// to a warning plus an empty (never nil) result so one missing metric never
// fails the whole history view.
func (c *Client) gpuHistoryRangeQuery(ctx context.Context, query string, start, end time.Time, step time.Duration, warnings *[]string) []UsageDataPoint {
	result, _, err := c.client.QueryRange(ctx, query, v1.Range{Start: start, End: end, Step: step})
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			*warnings = append(*warnings, fmt.Sprintf("query %q failed: %v", query, err))
		}
		return []UsageDataPoint{}
	}
	matrix, ok := result.(model.Matrix)
	if !ok || len(matrix) == 0 {
		return []UsageDataPoint{}
	}
	points := make([]UsageDataPoint, 0, len(matrix[0].Values))
	for _, sample := range matrix[0].Values {
		value := float64(sample.Value)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		points = append(points, UsageDataPoint{Timestamp: sample.Timestamp.Time(), Value: value})
	}
	return points
}

// memPctFromUsedFree derives framebuffer usage percent from windowed used
// and free series joined by timestamp.
func memPctFromUsedFree(used, free []UsageDataPoint) []UsageDataPoint {
	if len(used) == 0 {
		return []UsageDataPoint{}
	}
	freeByTime := make(map[time.Time]float64, len(free))
	for _, point := range free {
		freeByTime[point.Timestamp] = point.Value
	}
	out := make([]UsageDataPoint, 0, len(used))
	for _, point := range used {
		pct := 0.0
		total := point.Value + freeByTime[point.Timestamp]
		if total > 0 {
			pct = clampPercent(100 * point.Value / total)
		}
		out = append(out, UsageDataPoint{Timestamp: point.Timestamp, Value: pct})
	}
	return out
}
