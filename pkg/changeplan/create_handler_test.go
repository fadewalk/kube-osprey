package changeplan

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// newCreateRouter mounts the create endpoint the same way routes.go does,
// with a stub auth layer that injects the user like RequireAuth would.
func newCreateRouter(svc *Service, user model.User) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	group := r.Group("/api/v1/change-plans")
	group.Use(func(c *gin.Context) { c.Set("user", user); c.Next() })
	group.POST("/", svc.CreateChangePlan)
	return r
}

func postCreatePlan(t *testing.T, r *gin.Engine, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/change-plans/", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func validCreateBody() map[string]any {
	return map[string]any{
		"description": "one-click remediation",
		"steps": []map[string]any{
			{
				"toolName":    "delete_resource",
				"description": "remove broken configmap",
				"args":        map[string]any{"kind": "ConfigMap", "name": "stale", "namespace": "default"},
			},
			{
				"toolName": "create_resource",
				"args": map[string]any{
					"yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: fresh\n  namespace: default\n",
				},
			},
		},
	}
}

// TestCreateChangePlanEndpoint drives the happy path: 201, PENDING plan with
// blast radius, no approval-token leak, and auto-apply once approved.
func TestCreateChangePlanEndpoint(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	applied := make(chan string, 4)
	svc.execute = func(_ context.Context, _ *cluster.ClientSet, _ model.User, tool string, _ map[string]any) (string, error) {
		applied <- tool
		return "ok", nil
	}
	r := newCreateRouter(svc, creatorUser(1))

	rec := postCreatePlan(t, r, validCreateBody())
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	var stored model.ChangePlan
	if err := model.DB.Where("client_name = ?", UIClientName).First(&stored).Error; err != nil {
		t.Fatalf("plan not stored under %s: %v", UIClientName, err)
	}
	if stored.Status != model.ChangePlanPending {
		t.Fatalf("status = %s, want PENDING", stored.Status)
	}
	if stored.DangerLevel != model.DangerLevelHigh {
		t.Fatalf("danger = %s, want HIGH (delete step)", stored.DangerLevel)
	}

	// The response must not leak the approval token in any form.
	token := string(stored.ApprovalToken)
	if token == "" {
		t.Fatal("server-side token must exist after creation")
	}
	if strings.Contains(body, token) {
		t.Fatal("response body leaked the approval token")
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response unmarshal: %v", err)
	}
	if _, present := payload["approvalToken"]; present {
		t.Fatal("response contains approvalToken key")
	}
	if payload["blastRadiusJson"] == "" {
		t.Fatal("response missing blastRadiusJson")
	}
	if payload["status"] != model.ChangePlanPending {
		t.Fatalf("response status = %v, want PENDING", payload["status"])
	}
	steps, _ := payload["steps"].([]any)
	if len(steps) != 2 {
		t.Fatalf("response steps = %d, want 2", len(steps))
	}
	first, _ := steps[0].(map[string]any)
	if first["namespace"] != "default" || first["resource"] != "ConfigMap/stale" {
		t.Fatalf("step namespace=%v resource=%v", first["namespace"], first["resource"])
	}

	// Approval triggers the auto-apply for UI-created plans too.
	if err := svc.ApprovePlan(approverUser(), stored.ID); err != nil {
		t.Fatalf("ApprovePlan: %v", err)
	}
	var appliedPlan model.ChangePlan
	for i := 0; i < 40; i++ {
		model.DB.First(&appliedPlan, stored.ID)
		if appliedPlan.Status == model.ChangePlanApplied {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if appliedPlan.Status != model.ChangePlanApplied {
		t.Fatalf("status = %s, want APPLIED after approval", appliedPlan.Status)
	}
	if appliedPlan.ApprovalToken != "" {
		t.Fatal("token must be consumed after auto-apply")
	}
}

// TestCreateChangePlanValidation rejects malformed requests without leaving
// any plan row behind.
func TestCreateChangePlanValidation(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	r := newCreateRouter(svc, creatorUser(1))

	cases := []struct {
		name string
		body map[string]any
	}{
		{"no steps", map[string]any{"description": "d", "steps": []map[string]any{}}},
		{"no description", map[string]any{"steps": []map[string]any{{"toolName": "create_resource", "args": map[string]any{"yaml": "x"}}}}},
		{"missing args", map[string]any{"description": "d", "steps": []map[string]any{{"toolName": "create_resource"}}}},
		{"missing toolName", map[string]any{"description": "d", "steps": []map[string]any{{"args": map[string]any{}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postCreatePlan(t, r, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	t.Run("too many steps", func(t *testing.T) {
		steps := make([]map[string]any, 0, MaxCreatePlanSteps+1)
		for i := 0; i < MaxCreatePlanSteps+1; i++ {
			steps = append(steps, map[string]any{"toolName": "create_resource", "args": map[string]any{"yaml": "x"}})
		}
		rec := postCreatePlan(t, r, map[string]any{"description": "d", "steps": steps})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "too many steps") {
			t.Fatalf("body = %s", rec.Body.String())
		}
	})

	// No plan row may linger after any rejected request.
	var count int64
	model.DB.Model(&model.ChangePlan{}).Count(&count)
	if count != 0 {
		t.Fatalf("%d plan rows left after rejected requests", count)
	}
}

// TestCreateChangePlanRBACDenied maps authorization failure to 403 and marks
// the half-built plan FAILED instead of leaving it hanging.
func TestCreateChangePlanRBACDenied(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	svc.authorize = func(context.Context, *cluster.ClientSet, model.User, string, map[string]any) error {
		return fmt.Errorf("no delete permission in namespace default")
	}
	r := newCreateRouter(svc, creatorUser(1))

	rec := postCreatePlan(t, r, validCreateBody())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "step 1 failed") {
		t.Fatalf("body = %s, want failing step index", rec.Body.String())
	}
	var failed model.ChangePlan
	if err := model.DB.Where("status = ?", model.ChangePlanFailed).First(&failed).Error; err != nil {
		t.Fatal("failed creation must leave a FAILED plan for audit")
	}
	var pending int64
	model.DB.Model(&model.ChangePlan{}).Where("status IN ?", []string{model.ChangePlanCreated, model.ChangePlanPending}).Count(&pending)
	if pending != 0 {
		t.Fatalf("%d open plans left after denied creation", pending)
	}
}

// TestCreateChangePlanBadTool maps non-mutation tools to 400.
func TestCreateChangePlanBadTool(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	r := newCreateRouter(svc, creatorUser(1))

	body := validCreateBody()
	body["steps"] = []map[string]any{{
		"toolName": "get_pod_logs",
		"args":     map[string]any{"name": "p", "namespace": "default"},
	}}
	rec := postCreatePlan(t, r, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	var pending int64
	model.DB.Model(&model.ChangePlan{}).Where("status IN ?", []string{model.ChangePlanCreated, model.ChangePlanPending}).Count(&pending)
	if pending != 0 {
		t.Fatalf("%d open plans left after invalid tool", pending)
	}
}

// TestRequestClientNameCannotSpoofAutoApply ensures an attacker-supplied
// clientName never lands on the plan: only server-side constants may trigger
// auto-apply.
func TestRequestClientNameCannotSpoofAutoApply(t *testing.T) {
	setupPlanDB(t)
	svc := newTestService()
	r := newCreateRouter(svc, creatorUser(1))

	body := validCreateBody()
	body["clientName"] = WebhookClientName
	rec := postCreatePlan(t, r, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var stored model.ChangePlan
	if err := model.DB.First(&stored).Error; err != nil {
		t.Fatalf("load plan: %v", err)
	}
	if stored.ClientName != UIClientName {
		t.Fatalf("clientName = %q, want forced %q", stored.ClientName, UIClientName)
	}
}
