package changeplan

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
)

// MaxCreatePlanSteps caps how many steps a single REST-created plan may carry.
const MaxCreatePlanSteps = 20

// CanApproveChangePlans reports whether the user holds the change_plans
// approve permission evaluated cluster-wide.
func CanApproveChangePlans(user model.User) bool {
	return rbac.CanAccess(user, "change_plans", "approve", "", common.AllNamespaces)
}

func userFromGin(c *gin.Context) (model.User, bool) {
	raw, ok := c.Get("user")
	if !ok {
		return model.User{}, false
	}
	user, ok := raw.(model.User)
	return user, ok
}

// ListChangePlans serves the approval center; approvers see every plan,
// creators only their own.
func (s *Service) ListChangePlans(c *gin.Context) {
	user, ok := userFromGin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return
	}
	plans, err := s.ListPlansForUser(user, CanApproveChangePlans(user), strings.TrimSpace(c.Query("status")))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"plans": plans, "canApprove": CanApproveChangePlans(user)})
}

func (s *Service) GetChangePlan(c *gin.Context) {
	user, ok := userFromGin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return
	}
	planID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid plan id"})
		return
	}
	plan, err := s.GetPlanForUser(uint(planID), user, CanApproveChangePlans(user))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "plan not found"})
		return
	}
	c.JSON(http.StatusOK, plan)
}

// reviewChangePlan applies the human gate shared by approve and reject: a
// real approver, one distinct from the creator, and the approve permission.
func (s *Service) reviewChangePlan(c *gin.Context, review func(approver model.User, planID uint) error, result string) {
	user, ok := userFromGin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return
	}
	if !CanApproveChangePlans(user) {
		c.JSON(http.StatusForbidden, gin.H{"error": rbac.NoAccess(user.Key(), "approve", "change_plans", common.AllNamespaces, "")})
		return
	}
	planID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid plan id"})
		return
	}
	if err := review(user, uint(planID)); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": result})
}

func (s *Service) ApproveChangePlan(c *gin.Context) {
	s.reviewChangePlan(c, s.ApprovePlan, "approved")
}

func (s *Service) RejectChangePlan(c *gin.Context) {
	s.reviewChangePlan(c, s.RejectPlan, "rejected")
}

// PendingChangePlanCount powers the navigation badge.
func (s *Service) PendingChangePlanCount(c *gin.Context) {
	var count int64
	if err := model.DB.Model(&model.ChangePlan{}).
		Where("status = ?", model.ChangePlanPending).Count(&count).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": count})
}

// RollbackChangePlan reverts an APPLIED plan from its before/after
// snapshots; approver permission required.
func (s *Service) RollbackChangePlan(c *gin.Context) {
	user, ok := userFromGin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return
	}
	if !CanApproveChangePlans(user) {
		c.JSON(http.StatusForbidden, gin.H{"error": rbac.NoAccess(user.Key(), "approve", "change_plans", common.AllNamespaces, "")})
		return
	}
	planID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid plan id"})
		return
	}
	plan, err := s.RollbackPlan(c.Request.Context(), uint(planID))
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, plan)
}

type createChangePlanStepRequest struct {
	ToolName    string         `json:"toolName"`
	Description string         `json:"description"`
	Args        map[string]any `json:"args"`
}

type createChangePlanRequest struct {
	Description string                        `json:"description"`
	ClientName  string                        `json:"clientName"`
	Steps       []createChangePlanStepRequest `json:"steps"`
}

// CreateChangePlan implements the diagnostic "one-click change ticket" REST
// endpoint: the caller submits a full plan, every step goes through RBAC
// authorization plus a server-side dry-run, and the plan lands in PENDING for
// human approval. The approval token never leaves the server (json:"-");
// like chat plans, execution is triggered by the human approval itself and
// re-checks the creator's RBAC per step. The request's clientName is ignored:
// plans are always recorded as UIClientName so callers cannot spoof an
// auto-apply client identity.
func (s *Service) CreateChangePlan(c *gin.Context) {
	user, ok := userFromGin(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Not authenticated"})
		return
	}
	var req createChangePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: " + err.Error()})
		return
	}
	if strings.TrimSpace(req.Description) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "description is required"})
		return
	}
	if len(req.Steps) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one step is required"})
		return
	}
	if len(req.Steps) > MaxCreatePlanSteps {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("too many steps: %d (max %d)", len(req.Steps), MaxCreatePlanSteps)})
		return
	}
	for i, step := range req.Steps {
		if strings.TrimSpace(step.ToolName) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("step %d: toolName is required", i+1)})
			return
		}
		if step.Args == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("step %d: args is required", i+1)})
			return
		}
	}

	plan, _, err := s.CreatePlan(user, UIClientName, "", req.Description)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for i, stepReq := range req.Steps {
		if _, err := s.AppendStep(c.Request.Context(), user, plan.ID, stepReq.ToolName, stepReq.Description, stepReq.Args); err != nil {
			// Bury the half-built plan as FAILED so no CREATED row lingers,
			// mirroring the chat router's failure handling.
			model.DB.Model(&model.ChangePlan{}).Where("id = ?", plan.ID).
				Update("status", model.ChangePlanFailed)
			c.JSON(stepErrorStatus(err), gin.H{
				"error":     fmt.Sprintf("step %d failed: %v", i+1, err),
				"planId":    plan.ID,
				"planState": model.ChangePlanFailed,
			})
			return
		}
	}
	if err := s.FinalizePlan(user, plan.ID); err != nil {
		model.DB.Model(&model.ChangePlan{}).Where("id = ?", plan.ID).
			Update("status", model.ChangePlanFailed)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}

	fresh, err := s.GetPlanForUser(plan.ID, user, CanApproveChangePlans(user))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// ApprovalToken carries json:"-" so the response cannot leak it.
	c.JSON(http.StatusCreated, fresh)
}

// stepErrorStatus maps step-append failures to precise status codes.
func stepErrorStatus(err error) int {
	switch {
	case errors.Is(err, ErrToolNotAllowed), errors.Is(err, ErrUnknownCluster):
		return http.StatusBadRequest
	case errors.Is(err, ErrNotAuthorized):
		return http.StatusForbidden
	case errors.Is(err, ErrPlanNotOpen):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}
