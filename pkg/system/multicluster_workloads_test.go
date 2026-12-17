package system

import "testing"

func TestWorkloadClusterStatus(t *testing.T) {
	tests := []struct {
		desired, ready int32
		want           string
	}{
		{desired: 3, ready: 3, want: "healthy"},
		{desired: 3, ready: 0, want: "degraded"},
		{desired: 3, ready: 1, want: "progressing"},
		{desired: 0, ready: 0, want: "healthy"},
	}
	for _, tt := range tests {
		if got := workloadClusterStatus(tt.desired, tt.ready); got != tt.want {
			t.Fatalf("workloadClusterStatus(%d, %d) = %q, want %q", tt.desired, tt.ready, got, tt.want)
		}
	}
}

func TestAggregateWorkloadRows(t *testing.T) {
	rows := []workloadRow{
		{Cluster: "prod-a", Kind: "Deployment", Namespace: "shop", Name: "api", Desired: 3, Ready: 3},
		{Cluster: "prod-b", Kind: "Deployment", Namespace: "shop", Name: "api", Desired: 3, Ready: 1},
		{Cluster: "prod-a", Kind: "Deployment", Namespace: "shop", Name: "web", Desired: 2, Ready: 2},
		{Cluster: "prod-a", Kind: "StatefulSet", Namespace: "db", Name: "pg", Desired: 1, Ready: 1},
	}

	got := aggregateWorkloadRows(rows)
	if len(got) != 3 {
		t.Fatalf("got %d workloads, want 3: %+v", len(got), got)
	}
	// The partially ready workload is the only one with an issue, so it must
	// come first; the rest sort by namespace/name.
	if got[0].Name != "api" || got[0].Kind != "Deployment" {
		t.Fatalf("first workload = %+v, want Deployment/shop/api", got[0])
	}
	if got[0].TotalDesired != 6 || got[0].TotalReady != 4 {
		t.Fatalf("api totals = %d/%d, want 4/6", got[0].TotalReady, got[0].TotalDesired)
	}
	if len(got[0].Clusters) != 2 {
		t.Fatalf("api clusters = %+v", got[0].Clusters)
	}
	byCluster := map[string]crossClusterWorkloadCluster{}
	for _, c := range got[0].Clusters {
		byCluster[c.Cluster] = c
	}
	if byCluster["prod-a"].Status != "healthy" || byCluster["prod-b"].Status != "progressing" {
		t.Fatalf("unexpected per-cluster statuses: %+v", byCluster)
	}
	if got[1].Name != "pg" || got[2].Name != "web" {
		t.Fatalf("remaining order = %s, %s", got[1].Name, got[2].Name)
	}
}

func TestAggregateWorkloadRowsEmpty(t *testing.T) {
	got := aggregateWorkloadRows(nil)
	if len(got) != 0 {
		t.Fatalf("expected empty result, got %+v", got)
	}
}
