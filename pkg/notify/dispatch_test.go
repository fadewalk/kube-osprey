package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setExternalURL(t *testing.T, url string) {
	t.Helper()
	original := common.ExternalURL
	common.ExternalURL = url
	t.Cleanup(func() { common.ExternalURL = original })
}

func TestEventConstantsCoverApprovalLifecycle(t *testing.T) {
	for event, want := range map[string]string{
		EventPlanPending:  "plan_pending",
		EventPlanApproved: "plan_approved",
		EventPlanRejected: "plan_rejected",
		EventPlanApplied:  "plan_applied",
		EventPlanFailed:   "plan_failed",
	} {
		if event != want {
			t.Errorf("event constant %q != %q", event, want)
		}
	}
}

func TestBuildPlanMessageDetailURL(t *testing.T) {
	setExternalURL(t, "https://osprey.example.com/")
	e := PlanEvent{
		PlanID:           7,
		Description:      "重启 GPU 节点",
		Creator:          "agent",
		Approver:         "human",
		RiskLevel:        "critical",
		AffectedGPUCount: 4,
		Namespaces:       []string{"default"},
		Nodes:            []string{"gpu-node-1"},
		RiskReasons:      []string{"drain_node performs a node-level operation"},
	}
	msg := buildPlanMessage(EventPlanPending, e)
	want := "https://osprey.example.com/change-plans?planId=7"
	if msg.DetailURL != want {
		t.Fatalf("DetailURL = %q, want %q", msg.DetailURL, want)
	}
	if msg.DetailPath != "/change-plans?planId=7" {
		t.Fatalf("DetailPath = %q", msg.DetailPath)
	}
	for _, want := range []string{"变更计划待审批", "审批人: human", "风险等级: 极高（critical）", "受影响 GPU: 4 卡", "命名空间: default", "节点: gpu-node-1", "- drain_node"} {
		if !strings.Contains(msg.Text, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestBuildPlanMessageFallsBackToRelativePath(t *testing.T) {
	setExternalURL(t, "")
	for _, external := range []string{"", "not-a-url"} {
		common.ExternalURL = external
		msg := buildPlanMessage(EventPlanApproved, PlanEvent{PlanID: 9})
		if msg.DetailURL != "" {
			t.Errorf("external %q: DetailURL = %q, want empty", external, msg.DetailURL)
		}
		if msg.DetailPath != "/change-plans?planId=9" {
			t.Fatalf("external %q: DetailPath = %q", external, msg.DetailPath)
		}
		if !strings.Contains(msg.Title, "变更计划已通过") {
			t.Errorf("title = %q", msg.Title)
		}
	}
}

func TestBuildPlanMessageHonorsExplicitDetailURL(t *testing.T) {
	setExternalURL(t, "https://osprey.example.com")
	msg := buildPlanMessage(EventPlanRejected, PlanEvent{
		PlanID:    5,
		DetailURL: "http://alt.example.com/change-plans?planId=5",
	})
	if msg.DetailURL != "http://alt.example.com/change-plans?planId=5" {
		t.Fatalf("DetailURL = %q, want the explicit override", msg.DetailURL)
	}
}

func TestBuildPlanMessageTitlesPerEvent(t *testing.T) {
	cases := map[string]string{
		EventPlanPending:  "变更计划待审批",
		EventPlanApproved: "变更计划已通过",
		EventPlanRejected: "变更计划已驳回",
		EventPlanApplied:  "变更计划执行成功",
		EventPlanFailed:   "变更计划执行失败",
		"anything_else":   "变更计划更新",
	}
	for event, want := range cases {
		if title := buildPlanMessage(event, PlanEvent{PlanID: 1}).Title; !strings.Contains(title, want) {
			t.Errorf("event %q: title = %q, want prefix %q", event, title, want)
		}
	}
}

// dispatchRecorder captures the JSON bodies a dispatched notification
// delivers to a local webhook endpoint.
type dispatchRecorder struct {
	mu     sync.Mutex
	bodies []map[string]any
	server *httptest.Server
}

func newDispatchRecorder() *dispatchRecorder {
	rec := &dispatchRecorder{}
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

func (rec *dispatchRecorder) snapshot() []map[string]any {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]map[string]any(nil), rec.bodies...)
}

func setupNotifyDB(t *testing.T) {
	t.Helper()
	originalDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.NotificationChannel{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
	})
}

func TestDispatchPlanEventDeliversApprovalAndRejection(t *testing.T) {
	setupNotifyDB(t)
	setExternalURL(t, "https://osprey.example.com")
	rec := newDispatchRecorder()
	defer rec.server.Close()
	channel := model.NotificationChannel{
		Name: "ops", Type: "webhook", Endpoint: rec.server.URL,
		Events: "plan_pending,plan_approved,plan_rejected", Enabled: true,
	}
	if err := model.CreateNotificationChannel(&channel); err != nil {
		t.Fatalf("creating channel: %v", err)
	}

	DispatchPlanEvent(EventPlanApproved, PlanEvent{
		PlanID: 3, Description: "d", Creator: "agent", Approver: "human", RiskLevel: "high",
		Namespaces: []string{"default"}, Nodes: []string{"n1"}, RiskReasons: []string{"r1"},
	})
	DispatchPlanEvent(EventPlanRejected, PlanEvent{PlanID: 4, Description: "d", Creator: "agent", Approver: "human"})

	bodies := rec.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("delivered %d notifications, want 2", len(bodies))
	}
	approved := bodies[0]
	if approved["event"] != "plan_approved" || approved["planId"] != float64(3) {
		t.Fatalf("approved payload = %v", approved)
	}
	if approved["detailUrl"] != "https://osprey.example.com/change-plans?planId=3" {
		t.Fatalf("detailUrl = %v", approved["detailUrl"])
	}
	if !strings.Contains(approved["text"].(string), "审批人: human") {
		t.Fatalf("text missing approver: %v", approved["text"])
	}
	rejected := bodies[1]
	if rejected["event"] != "plan_rejected" || rejected["planId"] != float64(4) {
		t.Fatalf("rejected payload = %v", rejected)
	}

	// Delivery bookkeeping must be recorded on the channel.
	stored, err := model.GetNotificationChannel(channel.ID)
	if err != nil || stored.LastStatus != "ok" {
		t.Fatalf("channel delivery status not recorded: err=%v status=%q", err, stored.LastStatus)
	}
}

func TestHasSubscriberMatchesNewEvents(t *testing.T) {
	setupNotifyDB(t)
	if HasSubscriber(EventPlanApproved) || HasSubscriber(EventPlanRejected) {
		t.Fatal("no channels yet, must have no subscriber")
	}
	if err := model.CreateNotificationChannel(&model.NotificationChannel{
		Name: "approvals", Type: "webhook", Endpoint: "https://hook.example.com",
		Events: "plan_approved,plan_rejected", Enabled: true,
	}); err != nil {
		t.Fatalf("creating channel: %v", err)
	}
	if !HasSubscriber(EventPlanApproved) || !HasSubscriber(EventPlanRejected) {
		t.Fatal("channel subscribing to approval events must be reported")
	}
	if HasSubscriber(EventPlanPending) {
		t.Fatal("channel does not subscribe to plan_pending")
	}
}
