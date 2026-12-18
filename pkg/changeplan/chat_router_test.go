package changeplan

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// TestChatRouterSubmitAndAutoApply drives the embedded-assistant flow:
// submit creates a chat plan pending approval, and approving it applies
// the plan automatically without any token.
func TestChatRouterSubmitAndAutoApply(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	applied := make(chan string, 1)
	svc.execute = func(_ context.Context, _ *cluster.ClientSet, _ model.User, tool string, _ map[string]any) (string, error) {
		applied <- tool
		return "created", nil
	}
	router := svc.ChatRouter()
	creator := creatorUser(1)

	msg, meta, err := router.SubmitMutation(context.Background(), &cluster.ClientSet{Name: "test"}, creator,
		"create_resource", map[string]any{"yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\n  namespace: default\n"}, "sess-1")
	if err != nil {
		t.Fatalf("SubmitMutation: %v", err)
	}
	if msg == "" {
		t.Fatal("router must return a message for the model")
	}

	var plan model.ChangePlan
	if err := model.DB.Where("client_name = ?", ChatClientName).First(&plan).Error; err != nil {
		t.Fatalf("chat plan not found: %v", err)
	}
	if plan.Status != model.ChangePlanPending {
		t.Fatalf("status = %s, want PENDING", plan.Status)
	}
	if plan.AgentSessionID != "sess-1" {
		t.Fatalf("session id = %q", plan.AgentSessionID)
	}

	// The structured card mirrors the persisted plan and its blast radius.
	if meta == nil {
		t.Fatal("SubmitMutation must return plan card metadata")
	}
	if meta.ID != plan.ID {
		t.Fatalf("card id = %d, want %d", meta.ID, plan.ID)
	}
	if meta.Status != model.ChangePlanPending {
		t.Fatalf("card status = %q, want %q", meta.Status, model.ChangePlanPending)
	}
	if meta.RiskLevel != RiskLow {
		t.Fatalf("card riskLevel = %q, want %q", meta.RiskLevel, RiskLow)
	}
	if meta.URL != fmt.Sprintf("/change-plans?planId=%d", plan.ID) {
		t.Fatalf("card url = %q", meta.URL)
	}
	if len(meta.Namespaces) != 1 || meta.Namespaces[0] != "default" {
		t.Fatalf("card namespaces = %v, want [default]", meta.Namespaces)
	}
	if meta.AffectedGpuCount != 0 {
		t.Fatalf("card affectedGpuCount = %d, want 0", meta.AffectedGpuCount)
	}
	if meta.DangerLevel == "" {
		t.Fatal("card dangerLevel must not be empty")
	}

	// Non-mutation tools are rejected and bury the plan as FAILED.
	if _, _, err := router.SubmitMutation(context.Background(), &cluster.ClientSet{Name: "test"}, creator,
		"get_pod_logs", map[string]any{}, "sess-2"); err == nil {
		t.Fatal("non-mutation submission must surface as an error")
	}
	var failed model.ChangePlan
	if err := model.DB.Where("client_name = ? AND status = ?", ChatClientName, model.ChangePlanFailed).
		First(&failed).Error; err != nil {
		t.Fatal("failed submission must leave a FAILED plan for audit")
	}

	// Approval triggers the auto-apply.
	if err := svc.ApprovePlan(approverUser(), plan.ID); err != nil {
		t.Fatalf("ApprovePlan: %v", err)
	}
	select {
	case tool := <-applied:
		if tool != "create_resource" {
			t.Fatalf("applied tool = %s", tool)
		}
	case <-timeAfter(2 * time.Second):
		t.Fatal("auto-apply did not run")
	}
	var appliedPlan model.ChangePlan
	for i := 0; i < 20; i++ {
		model.DB.First(&appliedPlan, plan.ID)
		if appliedPlan.Status == model.ChangePlanApplied {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if appliedPlan.Status != model.ChangePlanApplied {
		t.Fatalf("status = %s, want APPLIED", appliedPlan.Status)
	}
	if appliedPlan.ApprovalToken != "" {
		t.Fatal("token must be consumed")
	}
}

func timeAfter(d time.Duration) <-chan time.Time {
	return time.After(d)
}

// TestChatRouterSubmitMetaCarriesBlastRadius verifies the card's risk fields
// are projected from the persisted blast radius, using a high-risk delete.
func TestChatRouterSubmitMetaCarriesBlastRadius(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	router := svc.ChatRouter()

	_, meta, err := router.SubmitMutation(context.Background(), &cluster.ClientSet{Name: "test"}, creatorUser(1),
		"delete_resource", map[string]any{"kind": "Deployment", "name": "web", "namespace": "prod"}, "sess-risk")
	if err != nil {
		t.Fatalf("SubmitMutation: %v", err)
	}
	if meta == nil {
		t.Fatal("card metadata missing")
	}
	if meta.RiskLevel != RiskHigh {
		t.Fatalf("riskLevel = %q, want %q", meta.RiskLevel, RiskHigh)
	}
	if meta.DangerLevel != model.DangerLevelHigh {
		t.Fatalf("dangerLevel = %q, want %q", meta.DangerLevel, model.DangerLevelHigh)
	}
	if len(meta.Namespaces) != 1 || meta.Namespaces[0] != "prod" {
		t.Fatalf("namespaces = %v, want [prod]", meta.Namespaces)
	}
	if meta.Status != model.ChangePlanPending {
		t.Fatalf("status = %q, want %q", meta.Status, model.ChangePlanPending)
	}
}
