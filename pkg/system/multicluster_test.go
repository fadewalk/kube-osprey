package system

import (
	"testing"
	"time"
)

func TestNodeCondition(t *testing.T) {
	tests := []struct {
		name        string
		total       int
		ready       int
		wantStatus  string
		wantReason  string
		wantMessage string
	}{
		{name: "all ready", total: 3, ready: 3, wantStatus: "True", wantReason: reasonClusterReady},
		{name: "some not ready", total: 3, ready: 1, wantStatus: "False", wantReason: reasonNodesNotReady, wantMessage: "2 of 3 nodes not ready"},
		{name: "no nodes", total: 0, ready: 0, wantStatus: "False", wantReason: reasonNoNodes, wantMessage: "cluster has no nodes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nodeCondition(tt.total, tt.ready)
			if got.Type != conditionTypeReady {
				t.Fatalf("type = %q, want %q", got.Type, conditionTypeReady)
			}
			if got.Status != tt.wantStatus || got.Reason != tt.wantReason || got.Message != tt.wantMessage {
				t.Fatalf("nodeCondition(%d, %d) = %+v", tt.total, tt.ready, got)
			}
		})
	}
}

func TestConditionSeverityOrder(t *testing.T) {
	unreachable := clusterCondition{Status: "False", Reason: reasonClusterUnreachable}
	degraded := clusterCondition{Status: "False", Reason: reasonNodesNotReady}
	noNodes := clusterCondition{Status: "False", Reason: reasonNoNodes}
	ready := clusterCondition{Status: "True", Reason: reasonClusterReady}

	if conditionSeverity(unreachable) >= conditionSeverity(degraded) {
		t.Fatalf("unreachable should sort before degraded")
	}
	if conditionSeverity(degraded) >= conditionSeverity(ready) {
		t.Fatalf("degraded should sort before ready")
	}
	if conditionSeverity(noNodes) >= conditionSeverity(ready) {
		t.Fatalf("no nodes should sort before ready")
	}
}

func TestUnreachableClusterSummary(t *testing.T) {
	agent := unreachableClusterSummary("edge", "waiting for cluster agent connection")
	if agent.Condition.Reason != reasonClusterAgentWaiting || agent.Status != "error" {
		t.Fatalf("agent summary = %+v", agent)
	}
	api := unreachableClusterSummary("prod", "dial tcp: i/o timeout")
	if api.Condition.Reason != reasonClusterUnreachable || api.Error != "dial tcp: i/o timeout" {
		t.Fatalf("api summary = %+v", api)
	}
	if api.Condition.Message == "" {
		t.Fatalf("expected condition message to be populated")
	}
}

func TestStampConditionKeepsTransitionTime(t *testing.T) {
	h := &MultiClusterOverviewHandler{}
	start := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	cond := clusterCondition{Status: "False", Reason: reasonClusterUnreachable}

	first := h.stampCondition("prod", cond, start)
	if first.LastTransitionTime != start.Format(time.RFC3339) {
		t.Fatalf("first transition = %q", first.LastTransitionTime)
	}

	second := h.stampCondition("prod", cond, start.Add(5*time.Minute))
	if second.LastTransitionTime != first.LastTransitionTime {
		t.Fatalf("same condition should keep LastTransitionTime, got %q", second.LastTransitionTime)
	}

	changed := h.stampCondition("prod", clusterCondition{Status: "True", Reason: reasonClusterReady}, start.Add(9*time.Minute))
	if changed.LastTransitionTime != start.Add(9*time.Minute).Format(time.RFC3339) {
		t.Fatalf("condition change should update LastTransitionTime, got %q", changed.LastTransitionTime)
	}
	if h.states["prod"].key != "True|"+reasonClusterReady {
		t.Fatalf("stored key = %q", h.states["prod"].key)
	}
}

func TestPruneStatesUsesExistingClusterSet(t *testing.T) {
	h := &MultiClusterOverviewHandler{}
	now := time.Now()
	h.stampCondition("prod", clusterCondition{Status: "True", Reason: reasonClusterReady}, now)
	h.stampCondition("staging", clusterCondition{Status: "True", Reason: reasonClusterReady}, now)

	h.pruneStates(map[string]struct{}{"prod": {}})
	if _, ok := h.states["staging"]; ok {
		t.Fatalf("staging state should be pruned")
	}
	if _, ok := h.states["prod"]; !ok {
		t.Fatalf("prod state should remain")
	}
}
