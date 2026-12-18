package gpu

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestClusterFleetStatus(t *testing.T) {
	cases := []struct {
		name  string
		entry FleetOverview
		want  string
	}{
		{"error wins", FleetOverview{Status: "reachable", CriticalFindings: 3, Error: "dial failed"}, FleetStatusUnreachable},
		{"critical", FleetOverview{CriticalFindings: 1}, FleetStatusDegraded},
		{"warning", FleetOverview{WarningFindings: 1}, FleetStatusDegraded},
		{"partial notes", FleetOverview{Notes: []string{"events: forbidden"}}, FleetStatusDegraded},
		{"unhealthy node", FleetOverview{Overview: Overview{Nodes: 2, HealthyNodes: 1}}, FleetStatusDegraded},
		{"quarantined", FleetOverview{Overview: Overview{Nodes: 2, HealthyNodes: 2, QuarantinedNodes: 1}}, FleetStatusDegraded},
		{"clean", FleetOverview{Overview: Overview{Nodes: 2, HealthyNodes: 2}}, FleetStatusHealthy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := clusterFleetStatus(tc.entry); got != tc.want {
				t.Errorf("clusterFleetStatus() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCollectFleetClusterMissingClient(t *testing.T) {
	entry := collectFleetCluster(context.Background(), "edge", nil, "waiting for cluster agent")
	if entry.Status != FleetStatusUnreachable || entry.Error != "waiting for cluster agent" {
		t.Fatalf("entry = %+v", entry)
	}
	fallback := collectFleetCluster(context.Background(), "empty", nil, "")
	if fallback.Error == "" || fallback.Status != FleetStatusUnreachable {
		t.Fatalf("fallback entry = %+v", fallback)
	}
}

func TestBuildFleetReportAggregatesAndSorts(t *testing.T) {
	clusters := []FleetOverview{
		{
			Cluster: "prod", Status: FleetStatusHealthy, Version: "v1.35.0",
			Overview: Overview{Nodes: 4, HealthyNodes: 4, Capacity: 16, Allocated: 8, Free: 8},
		},
		{
			Cluster: "train", Status: FleetStatusDegraded,
			Overview:         Overview{Nodes: 8, HealthyNodes: 7, QuarantinedNodes: 1, Capacity: 64, Allocated: 48, Free: 16, PendingGPUJobs: 4},
			CriticalFindings: 2, WarningFindings: 3, NodesAffected: 3, WorkloadsAffected: 1,
		},
		{
			Cluster: "edge", Status: FleetStatusUnreachable, Error: "dial timeout",
		},
		{
			Cluster: "staging", Status: FleetStatusDegraded,
			Overview:        Overview{Nodes: 2, HealthyNodes: 2, Capacity: 8, Allocated: 2, Free: 6, PendingGPUJobs: 1},
			WarningFindings: 4, NodesAffected: 1, WorkloadsAffected: 1,
		},
	}

	report := buildFleetReport(clusters)
	if report.GeneratedAt.IsZero() {
		t.Error("GeneratedAt is zero")
	}
	summary := report.Summary
	if summary.Clusters != 4 || summary.HealthyClusters != 1 || summary.DegradedClusters != 2 || summary.UnreachableClusters != 1 {
		t.Fatalf("cluster summary = %+v", summary)
	}
	if summary.Nodes != 14 || summary.HealthyNodes != 13 || summary.QuarantinedNodes != 1 {
		t.Errorf("node summary = %+v", summary)
	}
	if summary.Capacity != 88 || summary.Allocated != 58 || summary.Free != 30 || summary.PendingGPUJobs != 5 {
		t.Errorf("capacity summary = %+v", summary)
	}
	if summary.CriticalFindings != 2 || summary.WarningFindings != 7 || summary.NodesAffected != 4 || summary.WorkloadsAffected != 2 {
		t.Errorf("finding summary = %+v", summary)
	}
	order := []string{"edge", "train", "staging", "prod"}
	for i, name := range order {
		if report.Clusters[i].Cluster != name {
			t.Fatalf("cluster order[%d] = %q, want %q (all: %+v)", i, report.Clusters[i].Cluster, name, report.Clusters)
		}
	}
}

func TestBuildFleetReportEmptyIsJSONFriendly(t *testing.T) {
	report := buildFleetReport(nil)
	if report.Clusters == nil || len(report.Clusters) != 0 {
		t.Fatalf("clusters = %#v, want empty non-nil", report.Clusters)
	}
	if report.Summary.Clusters != 0 {
		t.Fatalf("summary = %+v", report.Summary)
	}
}

func TestCollectFleetClustersBoundsConcurrency(t *testing.T) {
	names := make([]string, 40)
	for i := range names {
		names[i] = "cluster-" + strconv.Itoa(i)
	}

	var current, peak atomic.Int64
	clusters := collectFleetClusters(names, func(name string) FleetOverview {
		inFlight := current.Add(1)
		for {
			old := peak.Load()
			if inFlight <= old || peak.CompareAndSwap(old, inFlight) {
				break
			}
		}
		time.Sleep(2 * time.Millisecond)
		current.Add(-1)
		return FleetOverview{Cluster: name}
	})

	if got := peak.Load(); got > fleetConcurrency {
		t.Fatalf("peak concurrency = %d, want <= %d", got, fleetConcurrency)
	}
	if len(clusters) != len(names) {
		t.Fatalf("results = %d, want %d", len(clusters), len(names))
	}
	for i, entry := range clusters {
		if entry.Cluster != names[i] {
			t.Fatalf("slot %d = %q, want %q", i, entry.Cluster, names[i])
		}
	}
}
