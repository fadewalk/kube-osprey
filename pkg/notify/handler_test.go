package notify

import (
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

func TestSanitizeEventsAcceptsApprovalLifecycle(t *testing.T) {
	got, err := sanitizeEvents("plan_pending,plan_approved,plan_rejected")
	if err != nil {
		t.Fatalf("sanitizeEvents: %v", err)
	}
	if got != "plan_pending,plan_approved,plan_rejected" {
		t.Fatalf("events = %q", got)
	}
}

func TestSanitizeEventsStripsWhitespaceAndDuplicates(t *testing.T) {
	got, err := sanitizeEvents(" plan_approved ,\tplan_approved\n,plan_rejected ")
	if err != nil {
		t.Fatalf("sanitizeEvents: %v", err)
	}
	if got != "plan_approved,plan_rejected" {
		t.Fatalf("events = %q", got)
	}
}

func TestSanitizeEventsDefaultsAndRejectsUnknown(t *testing.T) {
	if got, err := sanitizeEvents(""); err != nil || got != model.NotifyEventPlanPending {
		t.Fatalf("empty events = %q err=%v, want default plan_pending", got, err)
	}
	for _, bad := range []string{"plan_approve", "plan_pending,typo_event", "*"} {
		if _, err := sanitizeEvents(bad); err == nil {
			t.Errorf("events %q must be rejected", bad)
		}
	}
}

func TestNormalizeValidatesChannelAndEvents(t *testing.T) {
	req := channelRequest{
		Name:     "feishu ops",
		Type:     "Feishu",
		Endpoint: "https://open.feishu.cn/hook/x",
		Events:   "plan_approved,plan_rejected",
		Enabled:  func() *bool { v := false; return &v }(),
	}
	channel, problem := req.normalize()
	if problem != "" {
		t.Fatalf("normalize problem: %s", problem)
	}
	if channel.Type != "feishu" || channel.Events != "plan_approved,plan_rejected" || channel.Enabled {
		t.Fatalf("normalized channel = %+v", channel)
	}

	req.Events = "plan_approved,bogus"
	if _, problem := req.normalize(); problem == "" {
		t.Fatal("unknown event must be rejected by normalize")
	}

	req.Type = "irc"
	req.Events = "plan_pending"
	if _, problem := req.normalize(); problem != "unknown channel type" {
		t.Fatalf("problem = %q, want unknown channel type", problem)
	}
}
