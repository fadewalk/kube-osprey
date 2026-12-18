package changeplan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// notifyRecorder captures outbound webhook notifications during a test.
type notifyRecorder struct {
	mu     sync.Mutex
	bodies []map[string]any
	server *httptest.Server
}

func newNotifyRecorder() *notifyRecorder {
	rec := &notifyRecorder{}
	rec.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec.mu.Lock()
		rec.bodies = append(rec.bodies, body)
		rec.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	return rec
}

func (rec *notifyRecorder) snapshot() []map[string]any {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]map[string]any(nil), rec.bodies...)
}

// setupPlanNotifyDB extends the plan test DB with the notification channel
// table and registers one webhook channel subscribed to the whole lifecycle.
func setupPlanNotifyDB(t *testing.T, events string) *notifyRecorder {
	t.Helper()
	setupPlanDB(t)
	if err := model.DB.AutoMigrate(&model.NotificationChannel{}); err != nil {
		t.Fatalf("migrating notification channels: %v", err)
	}
	rec := newNotifyRecorder()
	t.Cleanup(rec.server.Close)
	if err := model.CreateNotificationChannel(&model.NotificationChannel{
		Name: "ops", Type: "webhook", Endpoint: rec.server.URL,
		Events: events, Enabled: true,
	}); err != nil {
		t.Fatalf("creating notification channel: %v", err)
	}
	return rec
}

func setNotifyExternalURL(t *testing.T, url string) {
	t.Helper()
	original := common.ExternalURL
	common.ExternalURL = url
	t.Cleanup(func() { common.ExternalURL = original })
}

func deleteDeploymentStep() map[string]any {
	return map[string]any{"kind": "Deployment", "name": "web", "namespace": "default"}
}

// TestLifecycleNotificationsApproveFlow verifies FinalizePlan, ApprovePlan and
// ApplyPlan each dispatch their event carrying the parsed blast radius and
// the deep link built from common.ExternalURL.
func TestLifecycleNotificationsApproveFlow(t *testing.T) {
	rec := setupPlanNotifyDB(t, "plan_pending,plan_approved,plan_applied")
	setNotifyExternalURL(t, "https://osprey.example.com")
	svc := newTestService()
	creator := creatorUser(1)

	plan, token, err := svc.CreatePlan(creator, "mcp-agent", "", "重启训练任务")
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if _, err := svc.AppendStep(context.Background(), creator, plan.ID, "delete_resource", "remove web", deleteDeploymentStep()); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	if err := svc.FinalizePlan(creator, plan.ID); err != nil {
		t.Fatalf("FinalizePlan: %v", err)
	}

	pending := rec.snapshot()
	if len(pending) != 1 {
		t.Fatalf("after finalize: %d notifications, want 1", len(pending))
	}
	if ev := pending[0]["event"]; ev != "plan_pending" {
		t.Fatalf("event = %v, want plan_pending", ev)
	}
	if planID := pending[0]["planId"]; planID != float64(plan.ID) {
		t.Fatalf("planId = %v, want %d", planID, plan.ID)
	}
	if pending[0]["riskLevel"] != "high" {
		t.Fatalf("riskLevel = %v, want high from blast radius", pending[0]["riskLevel"])
	}
	if want := fmt.Sprintf("https://osprey.example.com/change-plans?planId=%d", plan.ID); pending[0]["detailUrl"] != want {
		t.Fatalf("detailUrl = %v, want %q", pending[0]["detailUrl"], want)
	}
	blast, _ := pending[0]["blastRadius"].(map[string]any)
	if blast == nil {
		t.Fatalf("blastRadius missing: %v", pending[0])
	}
	if ns, _ := blast["namespaces"].([]any); len(ns) != 1 || ns[0] != "default" {
		t.Fatalf("blastRadius.namespaces = %v", blast["namespaces"])
	}
	reasons, _ := blast["riskReasons"].([]any)
	if len(reasons) == 0 {
		t.Fatal("blastRadius.riskReasons must carry the delete-workload reason")
	}

	if err := svc.ApprovePlan(approverUser(), plan.ID); err != nil {
		t.Fatalf("ApprovePlan: %v", err)
	}
	bodies := rec.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("after approve: %d notifications, want 2", len(bodies))
	}
	approved := bodies[1]
	if approved["event"] != "plan_approved" {
		t.Fatalf("event = %v, want plan_approved", approved["event"])
	}
	if approved["riskLevel"] != "high" {
		t.Fatalf("approved riskLevel = %v, want blast radius carried over", approved["riskLevel"])
	}
	if text, _ := approved["text"].(string); !strings.Contains(text, "审批人: human") {
		t.Fatalf("approved text missing approver: %q", text)
	}

	if _, err := svc.ApplyPlan(context.Background(), creator, plan.ID, token); err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}
	bodies = rec.snapshot()
	if len(bodies) != 3 {
		t.Fatalf("after apply: %d notifications, want 3", len(bodies))
	}
	if ev := bodies[2]["event"]; ev != "plan_applied" {
		t.Fatalf("event = %v, want plan_applied", ev)
	}
}

// TestLifecycleNotificationsRejectFlow verifies RejectPlan dispatches
// plan_rejected with the approver and blast radius, and degrades to the
// relative path when no external URL is configured.
func TestLifecycleNotificationsRejectFlow(t *testing.T) {
	rec := setupPlanNotifyDB(t, "plan_pending,plan_rejected")
	setNotifyExternalURL(t, "")
	svc := newTestService()
	creator := creatorUser(1)

	plan, _, err := svc.CreatePlan(creator, "mcp-agent", "", "清理资源")
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if _, err := svc.AppendStep(context.Background(), creator, plan.ID, "delete_resource", "remove web", deleteDeploymentStep()); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	if err := svc.FinalizePlan(creator, plan.ID); err != nil {
		t.Fatalf("FinalizePlan: %v", err)
	}
	pending := rec.snapshot()
	if len(pending) != 1 {
		t.Fatalf("after finalize: %d notifications, want 1", len(pending))
	}
	if _, hasURL := pending[0]["detailUrl"]; hasURL {
		t.Fatalf("detailUrl must be omitted without KUBE_OSPREY_EXTERNAL_URL: %v", pending[0]["detailUrl"])
	}

	if err := svc.RejectPlan(approverUser(), plan.ID); err != nil {
		t.Fatalf("RejectPlan: %v", err)
	}
	bodies := rec.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("after reject: %d notifications, want 2", len(bodies))
	}
	rejected := bodies[1]
	if rejected["event"] != "plan_rejected" {
		t.Fatalf("event = %v, want plan_rejected", rejected["event"])
	}
	if rejected["riskLevel"] != "high" {
		t.Fatalf("rejected riskLevel = %v, want blast radius carried over", rejected["riskLevel"])
	}
	if text, _ := rejected["text"].(string); !strings.Contains(text, "审批人: human") {
		t.Fatalf("rejected text missing approver: %q", text)
	}
}
