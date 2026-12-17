package gpu

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/prometheus"
)

func ownedNode(name, pod string) NodeGPU {
	owner := CardOwner{Namespace: "ml", Pod: pod}
	return NodeGPU{
		Name:        name,
		Ready:       true,
		Schedulable: true,
		Vendor:      VendorNVIDIA,
		Capacity:    4,
		Allocatable: 4,
		Free:        4,
		Cards: []Card{{
			Index:  0,
			Vendor: VendorNVIDIA,
			Owner:  &owner,
			Owners: []CardOwner{owner},
		}},
	}
}

func TestFilterNodeGPUs(t *testing.T) {
	nodes := []NodeGPU{
		ownedNode("gpu-a", "trainer-0"),
		ownedNode("gpu-b", "trainer-1"),
		{Name: "gpu-idle", Cards: []Card{{Index: 0, Vendor: VendorNVIDIA}}},
	}

	cases := []struct {
		name          string
		node, ns, pod string
		want          []string
	}{
		{"no filter returns everything", "", "", "", []string{"gpu-a", "gpu-b", "gpu-idle"}},
		{"exact node name", "gpu-b", "", "", []string{"gpu-b"}},
		{"unknown node name", "missing", "", "", nil},
		{"pod owner", "", "", "trainer-1", []string{"gpu-b"}},
		{"namespace only matches card owners", "", "ml", "", []string{"gpu-a", "gpu-b"}},
		{"pod and namespace", "", "ml", "trainer-0", []string{"gpu-a"}},
		{"pod in the wrong namespace", "", "other", "trainer-0", nil},
	}
	for _, tc := range cases {
		got := filterNodeGPUs(nodes, tc.node, tc.ns, tc.pod)
		if len(got) != len(tc.want) {
			t.Errorf("%s: filtered %d nodes, want %d", tc.name, len(got), len(tc.want))
			continue
		}
		for i := range got {
			if got[i].Name != tc.want[i] {
				t.Errorf("%s: node[%d] = %q, want %q", tc.name, i, got[i].Name, tc.want[i])
			}
		}
	}
}

func TestFilterNodeGPUsMatchesSharedCardOwners(t *testing.T) {
	primary := CardOwner{Namespace: "ml", Pod: "tenant-a"}
	secondary := CardOwner{Namespace: "team", Pod: "tenant-b"}
	node := NodeGPU{
		Name: "gpu-shared",
		Cards: []Card{{
			Index:  0,
			Owner:  &primary,
			Owners: []CardOwner{primary, secondary},
			Shared: true,
		}},
	}
	got := filterNodeGPUs([]NodeGPU{node}, "", "team", "tenant-b")
	if len(got) != 1 || got[0].Name != "gpu-shared" {
		t.Fatalf("filtered nodes = %+v, want the shared card's second tenant to match", got)
	}
	if still := filterNodeGPUs([]NodeGPU{node}, "", "team", "tenant-c"); len(still) != 0 {
		t.Fatalf("non-owning pod matched nodes %+v", still)
	}
}

func TestDecorateTelemetryMatchesUUIDThenIndex(t *testing.T) {
	nodes := []NodeGPU{{
		Name: "gpu-a",
		Cards: []Card{
			{Index: 0, UUID: "GPU-AAA", Vendor: VendorNVIDIA},
			{Index: 1, Vendor: VendorNVIDIA},
			{Index: 2, MIGProfile: "1g.5gb", Vendor: VendorNVIDIA},
		},
	}}
	fleet := &prometheus.GPUFleetMetrics{
		Available: true,
		Window:    "15m",
		Cards: []prometheus.GPUDCGMCardMetric{
			// UUID match beats the gpu-index fallback. MemTotalMiB is what the
			// real client merges from FB_USED + FB_FREE.
			{Node: "gpu-a", GPU: "7", UUID: "GPU-AAA", UtilInstant: 80, MemUsedMiB: 1024, MemFreeMiB: 3072, MemTotalMiB: 4096, TempCelsius: 65, PowerWatts: 300, XIDErrors: 13},
			{Node: "gpu-a", GPU: "1", UtilInstant: 50, MemUsedMiB: 512, MemFreeMiB: 512, MemTotalMiB: 1024, TempCelsius: 70, PowerWatts: 100},
		},
	}

	out := decorateTelemetry(nodes, fleet)

	if got := out[0].Cards[0].Telemetry; got == nil || got.UtilPct != 80 || got.XIDErrors != 13 || !got.Live {
		t.Fatalf("card 0 telemetry = %+v, want the UUID match", got)
	}
	if got := out[0].Cards[1].Telemetry; got == nil || got.UtilPct != 50 {
		t.Fatalf("card 1 telemetry = %+v, want the node+gpu index fallback", got)
	}
	if got := out[0].Cards[2].Telemetry; got != nil {
		t.Fatalf("MIG slice card telemetry = %+v, want nil without a UUID match", got)
	}

	summary := out[0].TelemetrySummary
	if summary == nil || !summary.Live {
		t.Fatalf("TelemetrySummary = %+v, want live", summary)
	}
	if summary.AvgUtilPct != 65 || summary.MaxTempCelsius != 70 || summary.TotalPowerWatts != 400 {
		t.Fatalf("TelemetrySummary aggregates = %+v, want avg=65 maxTemp=70 power=400", summary)
	}
	if summary.MemUsedMiB != 1536 || summary.MemTotalMiB != 5120 {
		t.Fatalf("TelemetrySummary memory = %+v, want used=1536 total=5120", summary)
	}

	// The input (owned by the shared snapshot cache) must stay untouched.
	if nodes[0].Cards[0].Telemetry != nil || nodes[0].TelemetrySummary != nil {
		t.Fatal("decorateTelemetry mutated its input slice")
	}
}

func TestDecorateTelemetryNoFleetDataIsNoop(t *testing.T) {
	nodes := []NodeGPU{ownedNode("gpu-a", "trainer-0")}
	for name, fleet := range map[string]*prometheus.GPUFleetMetrics{
		"nil fleet":    nil,
		"unavailable":  {Available: false},
		"no cards":     {Available: true, Cards: nil},
		"foreign card": {Available: true, Cards: []prometheus.GPUDCGMCardMetric{{Node: "elsewhere", GPU: "0"}}},
	} {
		_ = name
		out := decorateTelemetry(nodes, fleet)
		if out[0].Cards[0].Telemetry != nil || out[0].TelemetrySummary != nil {
			t.Errorf("fleet %q attached telemetry to an unmatched card", name)
		}
	}
}

// fakePromServer answers every instant query with one canned vector sample and
// every range query with a two-point matrix, all carrying the given labels.
func fakePromServer(t *testing.T, labels map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		metric := map[string]string{}
		maps.Copy(metric, labels)
		now := float64(time.Now().Unix())
		resultType := "vector"
		var result interface{}
		if r.URL.Path == "/api/v1/query_range" {
			resultType = "matrix"
			result = []map[string]interface{}{{
				"metric": metric,
				"values": []interface{}{
					[]interface{}{now, "10"},
					[]interface{}{now + 60, "20"},
				},
			}}
		} else {
			result = []map[string]interface{}{{
				"metric": metric,
				"value":  []interface{}{now, "42"},
			}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "success",
			"data":   map[string]interface{}{"resultType": resultType, "result": result},
		})
	}))
}

func newTestPromClient(t *testing.T, labels map[string]string) *prometheus.Client {
	t.Helper()
	server := fakePromServer(t, labels)
	t.Cleanup(server.Close)
	client, err := prometheus.NewClientWithRoundTripper(server.URL, http.DefaultTransport)
	if err != nil {
		t.Fatalf("NewClientWithRoundTripper() error = %v", err)
	}
	return client
}

func TestBuildNodesFusesLiveDCGMTelemetry(t *testing.T) {
	const clusterName = "svc-prom-e2e"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	cs.PromClient = newTestPromClient(t, map[string]string{
		"UUID":     "GPU-11111111-1111-1111-1111-111111111111",
		"Hostname": "gpu-a",
	})
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	nodes, err := BuildNodes(context.Background(), cs, clusterName, "", "", "", false)
	if err != nil {
		t.Fatalf("BuildNodes() error = %v", err)
	}
	if len(nodes) != 1 || nodes[0].Name != "gpu-a" {
		t.Fatalf("nodes = %+v, want gpu-a", nodes)
	}

	decorated := 0
	for _, card := range nodes[0].Cards {
		if card.Telemetry == nil {
			continue
		}
		decorated++
		if card.UUID != "GPU-11111111-1111-1111-1111-111111111111" {
			t.Fatalf("telemetry attached to card %d with UUID %q, want the UUID-pinned card", card.Index, card.UUID)
		}
		if card.Telemetry.UtilPct != 42 || !card.Telemetry.Live {
			t.Fatalf("card telemetry = %+v, want util=42 live", card.Telemetry)
		}
	}
	if decorated != 1 {
		t.Fatalf("decorated cards = %d, want exactly the UUID match", decorated)
	}
	summary := nodes[0].TelemetrySummary
	if summary == nil || !summary.Live || summary.AvgUtilPct != 42 || summary.TotalPowerWatts != 42 {
		t.Fatalf("TelemetrySummary = %+v, want the aggregated live reading", summary)
	}

	// The shared snapshot must not have been mutated by the decoration.
	snap := snapshots.lookup(clusterName)
	if snap == nil {
		t.Fatal("expected a cached snapshot")
	}
	for _, card := range snap.nodes[0].Cards {
		if card.Telemetry != nil {
			t.Fatal("decorateTelemetry wrote into the cached snapshot")
		}
	}
	if snap.nodes[0].TelemetrySummary != nil {
		t.Fatal("decorateTelemetry wrote a node summary into the cached snapshot")
	}
}

func TestBuildNodesWithoutPrometheusLeavesTelemetryNil(t *testing.T) {
	const clusterName = "svc-no-prom"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	nodes, err := BuildNodes(context.Background(), cs, clusterName, "", "", "", false)
	if err != nil {
		t.Fatalf("BuildNodes() error = %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("nodes = %d, want the one GPU node", len(nodes))
	}
	for _, card := range nodes[0].Cards {
		if card.Telemetry != nil {
			t.Fatalf("card %d telemetry = %+v, want nil without Prometheus", card.Index, card.Telemetry)
		}
	}
	if nodes[0].TelemetrySummary != nil {
		t.Fatal("TelemetrySummary set without Prometheus, want nil")
	}
}

func TestBuildNodesNilClientSet(t *testing.T) {
	if _, err := BuildNodes(context.Background(), nil, "ghost", "", "", "", false); err == nil {
		t.Fatal("BuildNodes(nil client set) succeeded, want an error")
	}
	if _, err := BuildOverview(context.Background(), nil, "ghost", false); err == nil {
		t.Fatal("BuildOverview(nil client set) succeeded, want an error")
	}
	if _, err := BuildQueue(context.Background(), nil, "ghost", false); err == nil {
		t.Fatal("BuildQueue(nil client set) succeeded, want an error")
	}
	if _, err := BuildDiagnosisForUser(context.Background(), nil, "ghost", evalUser("bob"), false); err == nil {
		t.Fatal("BuildDiagnosisForUser(nil client set) succeeded, want an error")
	}
	if _, err := BuildFinOps(context.Background(), nil, "ghost", "1h", 15, false); err == nil {
		t.Fatal("BuildFinOps(nil client set) succeeded, want an error")
	}
}

func TestBuildOverviewAggregatesSnapshot(t *testing.T) {
	const clusterName = "svc-overview"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	overview, err := BuildOverview(context.Background(), cs, clusterName, false)
	if err != nil {
		t.Fatalf("BuildOverview() error = %v", err)
	}
	want := Overview{Nodes: 1, HealthyNodes: 1, Capacity: 4, Allocated: 1, Free: 3, PendingGPUJobs: 1}
	if overview != want {
		t.Fatalf("BuildOverview() = %+v, want %+v", overview, want)
	}
}

func TestBuildQueueFromSnapshot(t *testing.T) {
	const clusterName = "svc-queue"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	report, err := BuildQueue(context.Background(), cs, clusterName, false)
	if err != nil {
		t.Fatalf("BuildQueue() error = %v", err)
	}
	if report.Summary.PendingPods != 1 || report.Summary.RequestedGPUs != 4 {
		t.Fatalf("summary = %+v, want one pending pod requesting 4 GPUs", report.Summary)
	}
	if len(report.Workloads) != 1 || report.Workloads[0].Workload == nil || report.Workloads[0].Workload.Name != "train-worker" {
		t.Fatalf("workloads = %+v, want the Job group", report.Workloads)
	}
}

func TestBuildFinOpsValidationAndDegradation(t *testing.T) {
	const clusterName = "svc-finops"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	if _, err := BuildFinOps(context.Background(), cs, clusterName, "9h", 15, false); err == nil {
		t.Fatal("BuildFinOps(window=9h) succeeded, want whitelist rejection")
	}
	if _, err := BuildFinOps(context.Background(), cs, clusterName, "1h", 150, false); err == nil {
		t.Fatal("BuildFinOps(threshold=150) succeeded, want range rejection")
	}

	report, err := BuildFinOps(context.Background(), cs, clusterName, "", 15, false)
	if err != nil {
		t.Fatalf("BuildFinOps() error = %v", err)
	}
	if report.Cluster != clusterName || report.Window != defaultFinOpsWindow {
		t.Fatalf("cluster/window = %q/%q", report.Cluster, report.Window)
	}
	if report.DCGMAvailable || report.DegradedReason == "" {
		t.Fatalf("dcgmAvailable=%v degradedReason=%q, want degraded without Prometheus", report.DCGMAvailable, report.DegradedReason)
	}
	if report.Summary.TotalAllocatable != 4 || report.Summary.TotalRequested != 1 {
		t.Fatalf("summary = %+v, want 4 allocatable and 1 requested", report.Summary)
	}
	if len(report.Namespaces) != 1 || report.Namespaces[0].Namespace != "ml" || report.Namespaces[0].RequestedGPUs != 1 {
		t.Fatalf("namespaces = %+v, want ml with one requested GPU", report.Namespaces)
	}
}

func TestBuildDiagnosisForUserKeepsPerUserLogGating(t *testing.T) {
	const clusterName = "svc-diag-user"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	// A user without pods/log sees the report plus an explicit note that logs
	// were skipped; nothing about their permissions leaks into the snapshot.
	report, err := BuildDiagnosisForUser(context.Background(), cs, clusterName, evalUser("bob"), false)
	if err != nil {
		t.Fatalf("BuildDiagnosisForUser() error = %v", err)
	}
	if report.Cluster != clusterName {
		t.Fatalf("cluster = %q", report.Cluster)
	}
	foundNote := false
	for _, note := range report.Notes {
		if strings.Contains(note, "missing pods/log permission") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatalf("notes = %v, want the pods/log permission skip note", report.Notes)
	}
	snap := snapshots.lookup(clusterName)
	if snap == nil {
		t.Fatal("expected a cached snapshot")
	}
	if len(snap.nodes) != 1 || snap.nodes[0].Cards[0].Telemetry != nil {
		t.Fatal("diagnosis enrichment must not write into the shared snapshot")
	}

	// A user who may read logs everywhere gets the same public report without
	// the permission note (the fetch itself fails silently on the fake client).
	privileged, err := BuildDiagnosisForUser(context.Background(), cs, clusterName, evalUser("alice", logAllNamespacesRole), false)
	if err != nil {
		t.Fatalf("BuildDiagnosisForUser(privileged) error = %v", err)
	}
	for _, note := range privileged.Notes {
		if strings.Contains(note, "missing pods/log permission") {
			t.Fatalf("privileged user got the permission note: %v", privileged.Notes)
		}
	}
}

func TestListNodesHandlerFiltersViaQueryParams(t *testing.T) {
	const clusterName = "svc-list-filter"
	cs := snapshotTestCluster(clusterName, newSnapshotCountingClient())
	invalidateSnapshot(clusterName)
	t.Cleanup(func() { invalidateSnapshot(clusterName) })

	handler := gpuGinHandler(cs, NewHandler().ListNodes)

	cases := []struct {
		path      string
		wantCount int
		wantFirst string
	}{
		{"/gpu/nodes", 1, "gpu-a"},
		{"/gpu/nodes?node=gpu-a", 1, "gpu-a"},
		{"/gpu/nodes?node=missing", 0, ""},
		{"/gpu/nodes?pod=trainer-0", 1, "gpu-a"},
		{"/gpu/nodes?pod=trainer-0&namespace=ml", 1, "gpu-a"},
		{"/gpu/nodes?pod=trainer-0&namespace=other", 0, ""},
		{"/gpu/nodes?namespace=ml", 1, "gpu-a"},
	}
	for _, tc := range cases {
		response := serveGin(t, handler, tc.path)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body=%s", tc.path, response.Code, response.Body.String())
		}
		var body struct {
			Nodes []NodeGPU `json:"nodes"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: response is not a node list: %v", tc.path, err)
		}
		if len(body.Nodes) != tc.wantCount {
			t.Errorf("%s: nodes = %d, want %d", tc.path, len(body.Nodes), tc.wantCount)
			continue
		}
		if tc.wantCount > 0 && body.Nodes[0].Name != tc.wantFirst {
			t.Errorf("%s: node[0] = %q, want %q", tc.path, body.Nodes[0].Name, tc.wantFirst)
		}
	}
}
