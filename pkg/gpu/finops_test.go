package gpu

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/prometheus"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	crclient "sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// ---------------------------------------------------------------------------
// fixtures
// ---------------------------------------------------------------------------

// finopsGPUNode builds a GPU node advertising count cards of one model.
func finopsGPUNode(name, model string, count int) *corev1.Node {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{
			Capacity:    corev1.ResourceList{"nvidia.com/gpu": gpuQuantity(count)},
			Allocatable: corev1.ResourceList{"nvidia.com/gpu": gpuQuantity(count)},
			Conditions:  []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
		},
	}
	if model != "" {
		node.Labels = map[string]string{"nvidia.com/gpu.product": model}
	}
	return node
}

// labeledGPUPod builds a scheduled GPU pod with team labels.
func labeledGPUPod(namespace, name, node string, count int, labels map[string]string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels},
		Spec: corev1.PodSpec{
			NodeName: node,
			Containers: []corev1.Container{{
				Name: "main",
				Resources: corev1.ResourceRequirements{
					Limits: corev1.ResourceList{"nvidia.com/gpu": gpuQuantity(count)},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

// finopsCluster builds an isolated snapshot-backed cluster from raw objects.
func finopsCluster(t *testing.T, name string, objects ...crclient.Object) *cluster.ClientSet {
	t.Helper()
	counting := &listCountingClient{}
	counting.Client = fake.NewClientBuilder().
		WithScheme(kube.GetScheme()).
		WithObjects(objects...).
		Build()
	cs := snapshotTestCluster(name, counting)
	invalidateSnapshot(name)
	t.Cleanup(func() { invalidateSnapshot(name) })
	return cs
}

// finopsMoneyCluster is the shared priced fleet: one H100 node, one A100 node
// and one unlabeled node, with pods spread across teams and namespaces.
func finopsMoneyCluster(t *testing.T, name string) *cluster.ClientSet {
	return finopsCluster(t, name,
		finopsGPUNode("n-h100", "NVIDIA H100 80GB HBM3", 4),
		finopsGPUNode("n-a100", "NVIDIA A100-SXM4-40GB", 4),
		finopsGPUNode("n-plain", "", 2),
		labeledGPUPod("ml", "alpha-a", "n-h100", 2, map[string]string{"kube-osprey.io/team": "alpha"}),
		labeledGPUPod("ml", "beta-b", "n-a100", 1, map[string]string{"team": "beta"}),
		labeledGPUPod("infra", "plain-c", "n-plain", 1, nil),
	)
}

func approxEqual(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.011 {
		t.Errorf("%s = %v, want %.2f", label, got, want)
	}
}

func teamByName(t *testing.T, teams []TeamGPUAllocation, team string) TeamGPUAllocation {
	t.Helper()
	for _, entry := range teams {
		if entry.Team == team {
			return entry
		}
	}
	t.Fatalf("team %q not found in %+v", team, teams)
	return TeamGPUAllocation{}
}

func nsByName(t *testing.T, list []NamespaceGPUAllocation, namespace string) NamespaceGPUAllocation {
	t.Helper()
	for _, entry := range list {
		if entry.Namespace == namespace {
			return entry
		}
	}
	t.Fatalf("namespace %q not found in %+v", namespace, list)
	return NamespaceGPUAllocation{}
}

// ---------------------------------------------------------------------------
// reference rates
// ---------------------------------------------------------------------------

func TestModelHourlyRate(t *testing.T) {
	cases := []struct {
		model    string
		usd, cny float64
	}{
		{"NVIDIA H100 80GB HBM3", 3.5, 25},
		{"H800-PCie-80G", 3.5, 25},
		{"gh200", 3.5, 25},
		{"NVIDIA A100-SXM4-40GB", 2.2, 16},
		{"A800", 2.2, 16},
		{"L40S", 1.4, 10},
		{"NVIDIA L40", 1.4, 10},
		{"A40", 1.4, 10},
		{"Tesla V100-SXM2-16GB", 1.0, 7},
		{"NVIDIA L4", 0.75, 5.5},
		{"NVIDIA A10", 0.75, 5.5},
		{"Tesla T4", 0.35, 2.5},
		{"", 1.5, 11},
		{"SomeFuture-XY9999", 1.5, 11},
	}
	for _, tc := range cases {
		if got := modelHourlyRate(tc.model, CurrencyUSD); got != tc.usd {
			t.Errorf("modelHourlyRate(%q, USD) = %v, want %v", tc.model, got, tc.usd)
		}
		if got := modelHourlyRate(tc.model, CurrencyCNY); got != tc.cny {
			t.Errorf("modelHourlyRate(%q, CNY) = %v, want %v", tc.model, got, tc.cny)
		}
	}
	// "A100" must match its own pattern before the shorter "A10".
	if got := modelHourlyRate("A100", CurrencyUSD); got != 2.2 {
		t.Errorf("modelHourlyRate(A100) = %v, want 2.2 (not the A10 rate)", got)
	}
}

// ---------------------------------------------------------------------------
// cost estimation
// ---------------------------------------------------------------------------

func TestBuildFinOpsWithOptionsEstimatesCostsByModel(t *testing.T) {
	const clusterName = "finops-mixed"
	cs := finopsMoneyCluster(t, clusterName)

	report, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	if report.Summary.Currency != CurrencyUSD {
		t.Errorf("currency = %q, want USD default", report.Summary.Currency)
	}
	if report.Summary.HourlyRate != 0 {
		t.Errorf("hourlyRate = %v, want 0 (per-model mix)", report.Summary.HourlyRate)
	}
	// 2x H100 ($3.5) + 1x A100 ($2.2) + 1x unknown ($1.5) = $10.7/h.
	approxEqual(t, "summary hourly", report.Summary.EstimatedHourlyCost, 10.7)
	approxEqual(t, "summary monthly", report.Summary.EstimatedMonthlyCost, 10.7*730)

	ml := nsByName(t, report.Namespaces, "ml")
	approxEqual(t, "ml hourly", ml.EstimatedHourlyCost, 9.2)
	approxEqual(t, "ml monthly", ml.EstimatedMonthlyCost, 9.2*730)
	infra := nsByName(t, report.Namespaces, "infra")
	approxEqual(t, "infra hourly (unknown model default)", infra.EstimatedHourlyCost, 1.5)

	// Teams sort by cost: alpha (2 H100) > beta (1 A100) > unassigned (1 unknown).
	if len(report.Teams) != 3 {
		t.Fatalf("teams = %+v, want 3", report.Teams)
	}
	if report.Teams[0].Team != "alpha" || report.Teams[1].Team != "beta" || report.Teams[2].Team != "unassigned" {
		t.Fatalf("team order = %q %q %q, want alpha beta unassigned",
			report.Teams[0].Team, report.Teams[1].Team, report.Teams[2].Team)
	}
	alpha := teamByName(t, report.Teams, "alpha")
	approxEqual(t, "alpha hourly", alpha.EstimatedHourlyCost, 7.0)
	approxEqual(t, "alpha monthly", alpha.EstimatedMonthlyCost, 7.0*730)
	if alpha.RequestedGPUs != 2 || alpha.Pods != 1 || alpha.SharePct != 20 {
		t.Errorf("alpha counters = %+v, want 2 gpus 1 pod 20%%", alpha)
	}
	if !reflect.DeepEqual(alpha.Namespaces, []string{"ml"}) {
		t.Errorf("alpha namespaces = %v, want [ml]", alpha.Namespaces)
	}
	if got := teamByName(t, report.Teams, "unassigned"); got.RequestedGPUs != 1 || !reflect.DeepEqual(got.Namespaces, []string{"infra"}) {
		t.Errorf("unassigned = %+v, want the unlabeled infra pod", got)
	}
}

func TestBuildFinOpsWithOptionsOverrideAndCurrency(t *testing.T) {
	const clusterName = "finops-cny"
	cs := finopsMoneyCluster(t, clusterName)

	report, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{
		Currency:   "cny", // lower-case must normalize
		HourlyRate: 2,
	})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	if report.Summary.Currency != CurrencyCNY || report.Summary.HourlyRate != 2 {
		t.Fatalf("currency/rate = %q/%v, want CNY/2", report.Summary.Currency, report.Summary.HourlyRate)
	}
	// 4 requested cards at the flat override.
	approxEqual(t, "summary hourly", report.Summary.EstimatedHourlyCost, 8)
	approxEqual(t, "alpha hourly", teamByName(t, report.Teams, "alpha").EstimatedHourlyCost, 4)

	for name, opts := range map[string]FinOpsOptions{
		"bad currency":  {Currency: "EUR"},
		"negative rate": {HourlyRate: -1},
		"nan rate":      {HourlyRate: math.NaN()},
		"inf rate":      {HourlyRate: math.Inf(1)},
	} {
		if _, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, opts); err == nil {
			t.Errorf("BuildFinOpsWithOptions(%s) succeeded, want rejection", name)
		}
	}
}

func TestFinOpsTeamLabelPriority(t *testing.T) {
	const clusterName = "finops-teams"
	cs := finopsCluster(t, clusterName,
		finopsGPUNode("n1", "NVIDIA H100", 8),
		labeledGPUPod("ml", "p-all", "n1", 1, map[string]string{
			"kube-osprey.io/team":       "ko",
			"team":                      "plain",
			"owner":                     "ow",
			"cost-center":               "cc",
			"app.kubernetes.io/part-of": "part",
		}),
		labeledGPUPod("ml", "p-team-owner", "n1", 1, map[string]string{"team": "plain", "owner": "ow"}),
		labeledGPUPod("ml", "p-owner", "n1", 1, map[string]string{"owner": "ow"}),
		labeledGPUPod("ml", "p-cc", "n1", 1, map[string]string{"cost-center": "cc"}),
		labeledGPUPod("ml", "p-part", "n1", 1, map[string]string{"app.kubernetes.io/part-of": "part"}),
		labeledGPUPod("ml", "p-blank", "n1", 1, map[string]string{"team": "   "}),
		labeledGPUPod("ml", "p-none", "n1", 1, nil),
	)

	report, err := BuildFinOps(context.Background(), cs, clusterName, "", 15, false)
	if err != nil {
		t.Fatalf("BuildFinOps() error = %v", err)
	}
	want := map[string]int{"ko": 1, "plain": 1, "ow": 1, "cc": 1, "part": 1, "unassigned": 2}
	if len(report.Teams) != len(want) {
		t.Fatalf("teams = %+v, want %d groups", report.Teams, len(want))
	}
	for team, gpus := range want {
		if got := teamByName(t, report.Teams, team); got.RequestedGPUs != gpus {
			t.Errorf("team %q gpus = %d, want %d", team, got.RequestedGPUs, gpus)
		}
	}
}

// ---------------------------------------------------------------------------
// waste plans
// ---------------------------------------------------------------------------

// planMutationToolDelete mirrors the tool name allowed by
// pkg/ai planMutationTools; pkg/gpu must not import pkg/ai (cycle), so the
// contract is asserted literally here.
const planMutationToolDelete = "delete_resource"

func TestMergeWasteBuildsPlansAndCosts(t *testing.T) {
	report := &FinOpsReport{
		CostEnabled: true,
		Summary:     FinOpsSummary{Currency: CurrencyUSD},
		Teams:       []TeamGPUAllocation{{Team: "alpha"}, {Team: "beta"}},
		teamByPod:   map[string]string{"ml/trainer-0": "alpha", "ml/zombie-0": "beta"},
	}
	waste := &prometheus.GPUWasteReport{Available: true, Candidates: []prometheus.GPUWasteCandidate{
		{
			Card:   prometheus.GPUDCGMCardMetric{Pod: "trainer-0", Namespace: "ml", Node: "gpu-a", GPU: "3", Model: "NVIDIA H100", UtilAvg: 1.2, MemUsedMiB: 8},
			Reason: prometheus.GPUWasteReasonFullyIdle, Detail: "avg SM utilization 1.2% <= 15.0% over 1h",
			Recommendation: "No workload is using this GPU.",
		},
		{
			Card:   prometheus.GPUDCGMCardMetric{Pod: "zombie-0", Namespace: "ml", Node: "gpu-b", GPU: "1", Model: "A100", UtilAvg: 3, MemUsedMiB: 8000},
			Reason: prometheus.GPUWasteReasonZombieAlloc,
		},
		{
			Card:   prometheus.GPUDCGMCardMetric{Node: "gpu-c", GPU: "0", Model: "T4"},
			Reason: prometheus.GPUWasteReasonFullyIdle,
		},
	}}

	report.mergeWaste(waste)

	if len(report.WasteCandidates) != 3 {
		t.Fatalf("candidates = %d, want 3", len(report.WasteCandidates))
	}
	approxEqual(t, "h100 monthly waste", report.WasteCandidates[0].EstimatedMonthlyWaste, 3.5*730)
	approxEqual(t, "a100 monthly waste", report.WasteCandidates[1].EstimatedMonthlyWaste, 2.2*730)
	approxEqual(t, "t4 monthly waste", report.WasteCandidates[2].EstimatedMonthlyWaste, 0.35*730)

	// The first two candidates carry a release plan aligned with the
	// delete_resource schema (kind/name/namespace, kind+name required).
	for i, pod := range map[int]string{0: "trainer-0", 1: "zombie-0"} {
		plan := report.WasteCandidates[i].SuggestedPlan
		if plan == nil {
			t.Fatalf("candidate %d has no plan, want one", i)
		}
		if plan.Title == "" || plan.Summary == "" || len(plan.Steps) != 1 {
			t.Fatalf("candidate %d plan shape = %+v", i, plan)
		}
		step := plan.Steps[0]
		if step.ToolName != planMutationToolDelete {
			t.Errorf("candidate %d tool = %q, want %q", i, step.ToolName, planMutationToolDelete)
		}
		if step.Args["kind"] != "Pod" || step.Args["name"] != pod || step.Args["namespace"] != "ml" {
			t.Errorf("candidate %d args = %v, want Pod/%s/ml", i, step.Args, pod)
		}
		for key := range step.Args {
			switch key {
			case "kind", "name", "namespace":
			default:
				t.Errorf("candidate %d args carry unknown key %q outside the delete_resource schema", i, key)
			}
		}
	}
	// A card without pod/namespace cannot be released by delete_resource.
	if report.WasteCandidates[2].SuggestedPlan != nil {
		t.Error("pod-less candidate got a plan, want none")
	}

	if report.Summary.IdleCandidateGPUs != 2 || report.Summary.ZombieAllocGPUs != 1 {
		t.Errorf("idle/zombie counts = %d/%d, want 2/1", report.Summary.IdleCandidateGPUs, report.Summary.ZombieAllocGPUs)
	}
	approxEqual(t, "wasted monthly", report.Summary.EstimatedWastedMonthlyCost, 3.5*730+2.2*730+0.35*730)
	if got := teamByName(t, report.Teams, "alpha"); got.WasteGPUs != 1 {
		t.Errorf("alpha waste gpus = %d, want 1", got.WasteGPUs)
	}
	if got := teamByName(t, report.Teams, "beta"); got.WasteGPUs != 1 {
		t.Errorf("beta waste gpus = %d, want 1", got.WasteGPUs)
	}
}

// TestFinOpsWasteItemJSONFlattens proves the embedded candidate serializes to
// exactly the legacy shape at the same level as the new cost fields, so old
// consumers keep parsing wasteCandidates without any change.
func TestFinOpsWasteItemJSONFlattens(t *testing.T) {
	candidate := prometheus.GPUWasteCandidate{
		Card:           prometheus.GPUDCGMCardMetric{Pod: "p", Namespace: "ns", Model: "H100"},
		Reason:         prometheus.GPUWasteReasonZombieAlloc,
		Detail:         "d",
		Recommendation: "r",
	}
	item := FinOpsWasteItem{GPUWasteCandidate: candidate, EstimatedMonthlyWaste: 2555}
	data, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var legacy prometheus.GPUWasteCandidate
	if err := json.Unmarshal(data, &legacy); err != nil {
		t.Fatalf("legacy parse of %s failed: %v", data, err)
	}
	if !reflect.DeepEqual(legacy, candidate) {
		t.Errorf("legacy round-trip = %+v, want %+v", legacy, candidate)
	}
	for _, key := range []string{`"reason"`, `"detail"`, `"recommendation"`, `"card"`, `"estimatedMonthlyWaste"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("json %s lacks flattened key %s", data, key)
		}
	}
}

// TestBuildFinOpsWastePlanEndToEnd drives the full DCGM path through the fake
// Prometheus server: one fully-idle H100 held by a team-labeled pod becomes a
// priced candidate with a release plan and a team waste count.
func TestBuildFinOpsWastePlanEndToEnd(t *testing.T) {
	const clusterName = "finops-prom"
	cs := finopsCluster(t, clusterName,
		finopsGPUNode("gpu-a", "NVIDIA H100", 4),
		labeledGPUPod("ml", "trainer-0", "gpu-a", 1, map[string]string{"team": "alpha"}),
	)
	cs.PromClient = newTestPromClient(t, map[string]string{
		"UUID":      "GPU-22222222-2222-2222-2222-222222222222",
		"Hostname":  "gpu-a",
		"gpu":       "0",
		"pod":       "trainer-0",
		"namespace": "ml",
		"modelName": "NVIDIA H100",
	})

	// Every fake series returns 42: below the 50% threshold, above the 256 MiB
	// idle-memory line is false (42 < 256), so the card is fully_idle.
	report, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{UtilThreshold: 50})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	if !report.DCGMAvailable {
		t.Fatalf("dcgmAvailable = false, notes = %v degraded = %q", report.Notes, report.DegradedReason)
	}
	if len(report.WasteCandidates) != 1 {
		t.Fatalf("candidates = %+v, want the single idle card", report.WasteCandidates)
	}
	item := report.WasteCandidates[0]
	if item.Reason != prometheus.GPUWasteReasonFullyIdle {
		t.Errorf("reason = %q, want fully_idle", item.Reason)
	}
	approxEqual(t, "monthly waste", item.EstimatedMonthlyWaste, 3.5*730)
	if item.SuggestedPlan == nil || len(item.SuggestedPlan.Steps) != 1 {
		t.Fatalf("plan = %+v, want one delete_resource step", item.SuggestedPlan)
	}
	step := item.SuggestedPlan.Steps[0]
	if step.ToolName != planMutationToolDelete || step.Args["name"] != "trainer-0" || step.Args["namespace"] != "ml" || step.Args["kind"] != "Pod" {
		t.Errorf("step = %+v, want delete_resource Pod trainer-0 in ml", step)
	}
	approxEqual(t, "summary wasted", report.Summary.EstimatedWastedMonthlyCost, 3.5*730)
	if got := teamByName(t, report.Teams, "alpha"); got.WasteGPUs != 1 {
		t.Errorf("alpha waste gpus = %d, want 1", got.WasteGPUs)
	}
}

// ---------------------------------------------------------------------------
// export endpoint
// ---------------------------------------------------------------------------

func serveExport(t *testing.T, cs *cluster.ClientSet, path string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/gpu/finops/export", gpuGinHandler(cs, NewHandler().ExportFinOps))
	request := httptest.NewRequest(http.MethodGet, path, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestExportFinOpsCSV(t *testing.T) {
	const clusterName = "finops-export"
	cs := finopsCluster(t, clusterName,
		finopsGPUNode("n1", "NVIDIA H100", 2),
		labeledGPUPod("ml", "=CMD|' /C calc'!A0", "n1", 1, map[string]string{"team": "=SUM(1+1)"}),
		labeledGPUPod("ml", "ok-pod", "n1", 1, map[string]string{"team": "alpha"}),
	)

	response := serveExport(t, cs, "/gpu/finops/export")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("content-type = %q, want text/csv", got)
	}
	if got := response.Header().Get("Content-Disposition"); got != `attachment; filename="gpu-finops-finops-export.csv"` {
		t.Errorf("content-disposition = %q", got)
	}
	body := response.Body.String()
	if !strings.HasPrefix(body, "\xEF\xBB\xBF") {
		t.Error("csv body lacks the UTF-8 BOM")
	}
	rows := strings.Split(strings.TrimPrefix(body, "\xEF\xBB\xBF"), "\n")
	if rows[0] != "section,name,namespaces,pod,node,gpu,model,reason,requested_gpus,pods,share_pct,waste_gpus,util_avg_pct,mem_used_mib,estimated_hourly_cost,estimated_monthly_cost,estimated_monthly_waste,currency" {
		t.Fatalf("header = %q", rows[0])
	}
	joined := strings.Join(rows, "\n")
	for _, want := range []string{
		"namespace,ml,ml,,,,NVIDIA H100,", // namespace row
		"team,alpha,ml,",                  // team row (alpha)
		"3.50,2555.00,,USD",               // per-card monthly cost
		"'=SUM(1+1)",                      // team label formula-neutralized
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("csv body missing %q:\n%s", want, joined)
		}
	}
	assertNoRawFormulaStarters(t, rows)
}

// TestBuildFinOpsCSVEscapesWasteRows drives the CSV renderer with hostile
// DCGM-derived strings (pod, namespace, model, joined namespaces) so every
// waste-section cell is provably formula-neutralized.
func TestBuildFinOpsCSVEscapesWasteRows(t *testing.T) {
	report := &FinOpsReport{
		CostEnabled: true,
		Summary:     FinOpsSummary{Currency: CurrencyUSD},
		Namespaces: []NamespaceGPUAllocation{{
			Namespace: "+1024*1024+30", RequestedGPUs: 1, Pods: 1, Models: []string{"H100"},
			EstimatedHourlyCost: 3.5, EstimatedMonthlyCost: 2555,
		}},
		Teams: []TeamGPUAllocation{{
			Team: "@team", RequestedGPUs: 1, Pods: 1, Namespaces: []string{"=ns", "\tns2"},
			EstimatedHourlyCost: 3.5, EstimatedMonthlyCost: 2555,
		}},
		WasteCandidates: []FinOpsWasteItem{{
			GPUWasteCandidate: prometheus.GPUWasteCandidate{
				Card: prometheus.GPUDCGMCardMetric{
					Pod: "=CMD|' /C calc'!A0", Namespace: "+HYPERLINK(\"http://evil\")", Node: "n1",
					GPU: "0", Model: "-MODEL", UtilAvg: 1.2, MemUsedMiB: 8,
				},
				Reason: prometheus.GPUWasteReasonFullyIdle,
			},
			EstimatedMonthlyWaste: 2555,
		}},
	}
	body := string(buildFinOpsCSV(report))
	rows := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	for _, want := range []string{
		"namespace,'+1024*1024+30",
		"team,'@team,'=ns;\tns2", // joined namespaces escaped once, as one cell
		"waste,'=CMD|' /C calc'!A0",
		"'+HYPERLINK", // quoted cell: "+HYPERLINK(""http://evil"")"
		"'-MODEL",
		"fully_idle",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("csv body missing %q:\n%s", want, body)
		}
	}
	assertNoRawFormulaStarters(t, rows)
}

// assertNoRawFormulaStarters fails when any comma-split CSV cell would start
// a formula in a spreadsheet (=, +, @ or a tab).
func assertNoRawFormulaStarters(t *testing.T, rows []string) {
	t.Helper()
	for _, line := range rows {
		for _, cell := range strings.Split(line, ",") {
			trimmed := strings.Trim(cell, `"`)
			if strings.HasPrefix(trimmed, "=") || strings.HasPrefix(trimmed, "+") ||
				strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "\t") {
				t.Errorf("unescaped formula cell %q in line %q", cell, line)
			}
		}
	}
}

func TestExportFinOpsJSONAndValidation(t *testing.T) {
	const clusterName = "finops-json"
	cs := finopsMoneyCluster(t, clusterName)

	response := serveExport(t, cs, "/gpu/finops/export?format=json")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("content-type = %q, want application/json", got)
	}
	if got := response.Header().Get("Content-Disposition"); got != `attachment; filename="gpu-finops-finops-json.json"` {
		t.Errorf("content-disposition = %q", got)
	}
	var report FinOpsReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("json export is not a FinOpsReport: %v", err)
	}
	approxEqual(t, "json export hourly", report.Summary.EstimatedHourlyCost, 10.7)
	if len(report.Teams) != 3 || report.DCGMAvailable {
		t.Fatalf("json export summary = %+v, want 3 teams and degraded DCGM", report.Summary)
	}

	for path, wantCode := range map[string]int{
		"/gpu/finops/export?format=xml":        http.StatusBadRequest,
		"/gpu/finops/export?currency=EUR":      http.StatusBadRequest,
		"/gpu/finops/export?hourlyRate=-1":     http.StatusBadRequest,
		"/gpu/finops/export?hourlyRate=abc":    http.StatusBadRequest,
		"/gpu/finops/export?window=9h":         http.StatusBadRequest,
		"/gpu/finops/export?utilThreshold=101": http.StatusBadRequest,
	} {
		if got := serveExport(t, cs, path); got.Code != wantCode {
			t.Errorf("GET %s = %d, want %d (body %s)", path, got.Code, wantCode, got.Body.String())
		}
	}
}

// TestExportFinOpsDegradedWithoutPrometheus pins the graceful-degradation
// contract: no Prometheus still exports priced namespace/team rows.
func TestExportFinOpsDegradedWithoutPrometheus(t *testing.T) {
	const clusterName = "finops-degraded"
	cs := finopsCluster(t, clusterName,
		finopsGPUNode("n1", "A100", 4),
		labeledGPUPod("ml", "a", "n1", 1, map[string]string{"team": "alpha"}),
	)
	response := serveExport(t, cs, "/gpu/finops/export?currency=CNY")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	// One A100 at the CNY reference rate: 16/h, 11680/month.
	if !strings.Contains(body, "16.00,11680.00,,CNY") {
		t.Errorf("degraded csv lacks the CNY cost row:\n%s", body)
	}
	if !strings.Contains(body, "team,alpha,ml") {
		t.Errorf("degraded csv lacks the team row:\n%s", body)
	}
}

func TestGetFinOpsAcceptsPricingParams(t *testing.T) {
	const clusterName = "finops-params"
	cs := finopsMoneyCluster(t, clusterName)
	gin.SetMode(gin.TestMode)
	handler := gpuGinHandler(cs, NewHandler().GetFinOps)

	response := serveGin(t, handler, "/gpu/finops?currency=cny&hourlyRate=2")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	var report FinOpsReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("response is not a FinOpsReport: %v", err)
	}
	if report.Summary.Currency != CurrencyCNY || report.Summary.HourlyRate != 2 {
		t.Fatalf("summary currency/rate = %q/%v, want CNY/2", report.Summary.Currency, report.Summary.HourlyRate)
	}
	approxEqual(t, "hourly", report.Summary.EstimatedHourlyCost, 8)

	if got := serveGin(t, handler, "/gpu/finops?currency=EUR"); got.Code != http.StatusBadRequest {
		t.Errorf("currency=EUR status = %d, want 400", got.Code)
	}
}

func TestCSVCellNeutralizesFormulaInjection(t *testing.T) {
	cases := map[string]string{
		"=CMD|' /C calc'!A0": "'=CMD|' /C calc'!A0",
		"+SUM(A1:A2)":        "'+SUM(A1:A2)",
		"-1+1":               "'-1+1",
		"@cmd":               "'@cmd",
		"\tinline":           "'\tinline",
		"\rcrlf":             "'\rcrlf",
		"normal":             "normal",
		"a=b":                "a=b", // only the first character matters
		"":                   "",
	}
	for input, want := range cases {
		if got := csvCell(input); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestExportFilenameSanitizes(t *testing.T) {
	cases := map[string]string{
		"prod-us-1":    "prod-us-1",
		"prod us":      "prod_us",
		"east\r\nx":    "east__x",
		"we;ird\"name": "we_ird_name",
		"":             "cluster",
	}
	for input, want := range cases {
		if got := exportFilename(input); got != want {
			t.Errorf("exportFilename(%q) = %q, want %q", input, got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// cost display toggle
// ---------------------------------------------------------------------------

// assertMoneyFreeReport fails when any money estimate survives a report built
// with the cost display off. Structure (card counts, teams, shares) must stay.
func assertMoneyFreeReport(t *testing.T, report *FinOpsReport) {
	t.Helper()
	if report.CostEnabled {
		t.Fatalf("costEnabled = true, want false")
	}
	if report.Summary.Currency != "" {
		t.Errorf("summary currency = %q, want empty", report.Summary.Currency)
	}
	if report.Summary.HourlyRate != 0 {
		t.Errorf("summary hourlyRate = %v, want 0", report.Summary.HourlyRate)
	}
	if report.Summary.EstimatedHourlyCost != 0 || report.Summary.EstimatedMonthlyCost != 0 ||
		report.Summary.EstimatedWastedMonthlyCost != 0 {
		t.Errorf("summary costs = hourly %v / monthly %v / wasted %v, want zeros",
			report.Summary.EstimatedHourlyCost, report.Summary.EstimatedMonthlyCost, report.Summary.EstimatedWastedMonthlyCost)
	}
	for _, ns := range report.Namespaces {
		if ns.EstimatedHourlyCost != 0 || ns.EstimatedMonthlyCost != 0 {
			t.Errorf("namespace %q costs = %v/%v, want zeros", ns.Namespace, ns.EstimatedHourlyCost, ns.EstimatedMonthlyCost)
		}
	}
	for _, team := range report.Teams {
		if team.EstimatedHourlyCost != 0 || team.EstimatedMonthlyCost != 0 {
			t.Errorf("team %q costs = %v/%v, want zeros", team.Team, team.EstimatedHourlyCost, team.EstimatedMonthlyCost)
		}
	}
	for _, item := range report.WasteCandidates {
		if item.EstimatedMonthlyWaste != 0 {
			t.Errorf("waste %s/%s monthly = %v, want 0", item.Card.Namespace, item.Card.Pod, item.EstimatedMonthlyWaste)
		}
	}
	for _, skew := range report.SkewPods {
		if skew.EstimatedMonthlyWaste != 0 {
			t.Errorf("skew %s/%s monthly = %v, want 0", skew.Namespace, skew.Pod, skew.EstimatedMonthlyWaste)
		}
	}
}

func TestBuildFinOpsWithOptionsCostDisplayDisabled(t *testing.T) {
	const clusterName = "finops-nocost"
	cs := finopsMoneyCluster(t, clusterName)
	disabled := false

	// Even with pricing params supplied, the toggle zeroes every estimate.
	report, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{
		Currency:           "cny",
		HourlyRate:         2,
		CostDisplayEnabled: &disabled,
	})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	assertMoneyFreeReport(t, report)

	// The structure stays stable: allocation facts survive the money strip.
	if report.Summary.TotalAllocatable != 10 || report.Summary.TotalRequested != 4 || report.Summary.RequestedPct != 40 {
		t.Errorf("summary allocation = %d cards / %d requested / %v%%, want 10/4/40",
			report.Summary.TotalAllocatable, report.Summary.TotalRequested, report.Summary.RequestedPct)
	}
	ml := nsByName(t, report.Namespaces, "ml")
	if ml.RequestedGPUs != 3 || ml.Pods != 2 {
		t.Errorf("ml allocation = %+v, want 3 gpus / 2 pods", ml)
	}
	if len(report.Teams) != 3 {
		t.Fatalf("teams = %+v, want 3", report.Teams)
	}
	if got := teamByName(t, report.Teams, "alpha"); got.RequestedGPUs != 2 || got.SharePct != 20 {
		t.Errorf("alpha = %+v, want 2 gpus / 20%%", got)
	}

	// The JSON form stays a stable structure with costEnabled:false.
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if !strings.Contains(string(data), `"costEnabled":false`) {
		t.Errorf("json %s lacks costEnabled:false", data)
	}
	if !strings.Contains(string(data), `"currency":""`) {
		t.Errorf("json %s lacks the empty currency", data)
	}

	// A nil toggle resolves against the (uninitialized) database and fails
	// open to the priced default.
	defaultReport, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	if !defaultReport.CostEnabled || defaultReport.Summary.Currency != CurrencyUSD {
		t.Fatalf("default report costEnabled/currency = %v/%q, want true/USD",
			defaultReport.CostEnabled, defaultReport.Summary.Currency)
	}
}

// TestFinOpsCostDisplayDisabledZeroesWasteAndPlan drives the full DCGM path:
// the idle card still becomes a candidate with a release plan, but no money
// appears anywhere — the plan summary describes cards, utilization and memory.
func TestFinOpsCostDisplayDisabledZeroesWasteAndPlan(t *testing.T) {
	const clusterName = "finops-nocost-waste"
	cs := finopsCluster(t, clusterName,
		finopsGPUNode("gpu-a", "NVIDIA H100", 4),
		labeledGPUPod("ml", "trainer-0", "gpu-a", 1, map[string]string{"team": "alpha"}),
	)
	cs.PromClient = newTestPromClient(t, map[string]string{
		"UUID":      "GPU-22222222-2222-2222-2222-222222222222",
		"Hostname":  "gpu-a",
		"gpu":       "0",
		"pod":       "trainer-0",
		"namespace": "ml",
		"modelName": "NVIDIA H100",
	})

	disabled := false
	report, err := BuildFinOpsWithOptions(context.Background(), cs, clusterName, FinOpsOptions{
		UtilThreshold:      50,
		CostDisplayEnabled: &disabled,
	})
	if err != nil {
		t.Fatalf("BuildFinOpsWithOptions() error = %v", err)
	}
	if !report.DCGMAvailable {
		t.Fatalf("dcgmAvailable = false, notes = %v degraded = %q", report.Notes, report.DegradedReason)
	}
	assertMoneyFreeReport(t, report)

	if len(report.WasteCandidates) != 1 {
		t.Fatalf("candidates = %+v, want the single idle card", report.WasteCandidates)
	}
	item := report.WasteCandidates[0]
	plan := item.SuggestedPlan
	if plan == nil {
		t.Fatal("cost-disabled candidate lost its release plan")
	}
	for _, banned := range []string{"Estimated saving", "/month", "USD", "CNY", "$"} {
		if strings.Contains(plan.Summary, banned) {
			t.Errorf("plan summary %q mentions %q, want a money-free description", plan.Summary, banned)
		}
	}
	for _, want := range []string{
		"Releases 1 idle card",
		"NVIDIA H100 on gpu-a",
		"avg SM utilization 42.0%",
		"42 MiB memory used",
	} {
		if !strings.Contains(plan.Summary, want) {
			t.Errorf("plan summary %q lacks %q", plan.Summary, want)
		}
	}

	// Team attribution and idle counts survive the money strip.
	if got := teamByName(t, report.Teams, "alpha"); got.WasteGPUs != 1 {
		t.Errorf("alpha waste gpus = %d, want 1", got.WasteGPUs)
	}
	if report.Summary.IdleCandidateGPUs != 1 {
		t.Errorf("idle candidates = %d, want 1", report.Summary.IdleCandidateGPUs)
	}
}

func TestMergeSkewZeroesWasteWhenCostDisabled(t *testing.T) {
	report := &FinOpsReport{}
	pods := []corev1.Pod{*labeledGPUPod("ml", "skewed-0", "gpu-a", 2, nil)}
	cards := []prometheus.GPUDCGMCardMetric{
		{Node: "gpu-a", GPU: "0", Pod: "skewed-0", Namespace: "ml", Model: "NVIDIA H100", UtilAvg: 80, HasUtilAvg: true},
		{Node: "gpu-a", GPU: "1", Pod: "skewed-0", Namespace: "ml", Model: "NVIDIA H100", UtilAvg: 3, HasUtilAvg: true},
	}

	report.mergeSkew(cards, pods, nil)

	if len(report.SkewPods) != 1 {
		t.Fatalf("skew pods = %+v, want 1", report.SkewPods)
	}
	skew := report.SkewPods[0]
	if skew.EstimatedMonthlyWaste != 0 {
		t.Errorf("skew monthly waste = %v, want 0 with cost display off", skew.EstimatedMonthlyWaste)
	}
	if skew.BusyCards != 1 || skew.IdleCards != 1 {
		t.Errorf("skew busy/idle = %d/%d, want 1/1 (utilization facts stay)", skew.BusyCards, skew.IdleCards)
	}
}

// TestBuildFinOpsCSVOmitsCostColumnsWhenDisabled pins the export contract: a
// cost-disabled report drops the four pricing columns from header and rows
// while topology, card counts, teams, utilization and recommendations stay.
func TestBuildFinOpsCSVOmitsCostColumnsWhenDisabled(t *testing.T) {
	// The fixture deliberately carries non-zero money values to prove the
	// renderer drops them instead of relying on the build zeroing them.
	report := &FinOpsReport{
		Summary: FinOpsSummary{Currency: CurrencyUSD, EstimatedHourlyCost: 7},
		Namespaces: []NamespaceGPUAllocation{{
			Namespace: "ml", RequestedGPUs: 2, Pods: 1, Models: []string{"H100"},
			EstimatedHourlyCost: 3.5, EstimatedMonthlyCost: 2555,
		}},
		Teams: []TeamGPUAllocation{{
			Team: "alpha", RequestedGPUs: 2, Pods: 1, Namespaces: []string{"ml"},
			EstimatedHourlyCost: 3.5, EstimatedMonthlyCost: 2555,
		}},
		WasteCandidates: []FinOpsWasteItem{{
			GPUWasteCandidate: prometheus.GPUWasteCandidate{
				Card:   prometheus.GPUDCGMCardMetric{Pod: "trainer-0", Namespace: "ml", Node: "gpu-a", GPU: "0", Model: "H100", UtilAvg: 1.2, MemUsedMiB: 8},
				Reason: prometheus.GPUWasteReasonFullyIdle,
			},
			EstimatedMonthlyWaste: 2555,
		}},
	}

	body := string(buildFinOpsCSV(report))
	rows := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	wantHeader := "section,name,namespaces,pod,node,gpu,model,reason,requested_gpus,pods,share_pct,waste_gpus,util_avg_pct,mem_used_mib"
	if rows[0] != wantHeader {
		t.Fatalf("header = %q, want %q", rows[0], wantHeader)
	}
	for _, banned := range []string{
		"estimated_hourly_cost", "estimated_monthly_cost", "estimated_monthly_waste", "currency",
		"3.50", "2555.00", "7.00", "USD",
	} {
		if strings.Contains(body, banned) {
			t.Errorf("cost-disabled csv contains %q:\n%s", banned, body)
		}
	}
	for _, want := range []string{"namespace,ml,", "team,alpha,", "waste,trainer-0,", "fully_idle"} {
		if !strings.Contains(body, want) {
			t.Errorf("csv body missing %q:\n%s", want, body)
		}
	}
}
