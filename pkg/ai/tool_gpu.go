package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/gpu"
	pkgmodel "github.com/fadewalk/kube-osprey/pkg/model"
)

// The GPU observability, FinOps and causal diagnosis read models are exposed to
// the assistant as pure read-only tools. Everything here delegates to
// pkg/gpu, which already owns caching, DCGM degradation and the per-user
// pods/log gating of the diagnosis report; these wrappers only parse arguments
// and keep the serialized output bounded.

const (
	// defaultGPUFinOpsWindow matches gpu.BuildFinOps' own default.
	defaultGPUFinOpsWindow = "1h"
	// defaultGPUFinOpsUtilThreshold is the idle-utilization cut-off (percent)
	// a waste candidate must stay below.
	defaultGPUFinOpsUtilThreshold = 15.0

	// maxGPUToolOutput caps a serialized GPU report so a large fleet cannot
	// flood the conversation. Narrow it with the tool filters (node, namespace,
	// pod) when the tail is needed.
	maxGPUToolOutput = 20000
)

func executeGetGPUOverview(ctx context.Context, cs *cluster.ClientSet) (string, bool) {
	overview, err := gpu.BuildOverview(ctx, cs, cs.Name, false)
	if err != nil {
		return "Error building GPU overview: " + err.Error(), true
	}
	return marshalGPUToolResult(overview)
}

func executeListGPUNodes(ctx context.Context, cs *cluster.ClientSet, args map[string]interface{}) (string, bool) {
	node, _ := args["node"].(string)
	namespace, _ := args["namespace"].(string)
	pod, _ := args["pod"].(string)
	nodes, err := gpu.BuildNodes(ctx, cs, cs.Name, node, namespace, pod, false)
	if err != nil {
		return "Error listing GPU nodes: " + err.Error(), true
	}
	return marshalGPUToolResult(map[string]interface{}{"count": len(nodes), "nodes": nodes})
}

func executeGetGPUQueue(ctx context.Context, cs *cluster.ClientSet) (string, bool) {
	report, err := gpu.BuildQueue(ctx, cs, cs.Name, false)
	if err != nil {
		return "Error building GPU queue report: " + err.Error(), true
	}
	return marshalGPUToolResult(report)
}

// executeGetGPUDiagnosis keeps the per-user model: pkg/gpu only fetches pod log
// fingerprints for namespaces where this user holds pods/log, and never caches
// user-derived findings into the shared snapshot.
func executeGetGPUDiagnosis(ctx context.Context, cs *cluster.ClientSet, user pkgmodel.User) (string, bool) {
	report, err := gpu.BuildDiagnosisForUser(ctx, cs, cs.Name, user, false)
	if err != nil {
		return "Error building GPU diagnosis: " + err.Error(), true
	}
	return marshalGPUToolResult(report)
}

func executeGetGPUFinOps(ctx context.Context, cs *cluster.ClientSet, args map[string]interface{}) (string, bool) {
	window, _ := args["window"].(string)
	if window == "" {
		window = defaultGPUFinOpsWindow
	}
	threshold := defaultGPUFinOpsUtilThreshold
	switch value := args["util_threshold"].(type) {
	case float64:
		threshold = value
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return "Error: util_threshold must be a number between 0 and 100", true
		}
		threshold = parsed
	}
	// BuildFinOps validates the window whitelist and the [0,100] threshold.
	report, err := gpu.BuildFinOps(ctx, cs, cs.Name, window, threshold, false)
	if err != nil {
		return "Error building GPU FinOps report: " + err.Error(), true
	}
	return marshalGPUToolResult(report)
}

// marshalGPUToolResult renders a GPU report as compact JSON, truncating with a
// pointer to the available filters when a fleet outgrows the cap.
func marshalGPUToolResult(payload interface{}) (string, bool) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "Error encoding GPU report: " + err.Error(), true
	}
	if len(data) <= maxGPUToolOutput {
		return string(data), false
	}
	return fmt.Sprintf("%s\n...[truncated at %d of %d bytes; narrow the result with the node/namespace/pod filters]",
		string(data[:maxGPUToolOutput]), maxGPUToolOutput, len(data)), false
}
