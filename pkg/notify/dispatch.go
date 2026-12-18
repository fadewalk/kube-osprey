package notify

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// Event kinds dispatched to subscribed channels. They mirror the constants
// in pkg/model but live here so callers stay short.
const (
	EventPlanPending  = model.NotifyEventPlanPending
	EventPlanApproved = model.NotifyEventPlanApproved
	EventPlanRejected = model.NotifyEventPlanRejected
	EventPlanApplied  = model.NotifyEventPlanApplied
	EventPlanFailed   = model.NotifyEventPlanFailed

	EventAlertFiring  = model.NotifyEventAlertFiring
	EventEventWarning = model.NotifyEventEventWarning
)

var dispatchMu sync.Mutex

// HasSubscriber reports whether any enabled channel subscribes to event.
// Polling sources use it to skip work when nobody is listening.
func HasSubscriber(event string) bool {
	channels, err := model.ListEnabledNotificationChannels()
	if err != nil {
		return false
	}
	for _, channel := range channels {
		if channel.SubscribesTo(event) {
			return true
		}
	}
	return false
}

// Dispatch delivers a plain title/text notification to every enabled channel
// subscribed to event. Simple callers (alert poller, tests) use it; plan
// lifecycle callers should use DispatchPlanEvent for the structured form.
func Dispatch(event, title, text string) {
	DispatchMessage(event, Message{Title: title, Text: text})
}

// DispatchMessage delivers msg to every enabled channel subscribed to event,
// updating each channel's delivery bookkeeping. Failures are logged and
// recorded on the channel — delivery never blocks the caller.
func DispatchMessage(event string, msg Message) {
	channels, err := model.ListEnabledNotificationChannels()
	if err != nil {
		slog.Error("notify: failed to list channels", "event", event, "err", err)
		return
	}
	dispatchMu.Lock()
	defer dispatchMu.Unlock()

	sent := 0
	for _, channel := range channels {
		if !channel.SubscribesTo(event) {
			continue
		}
		err := Send(channel, msg)
		if err != nil {
			slog.Warn("notify: delivery failed", "channel", channel.Name, "event", event, "err", err)
			status := "failed"
			if uerr := model.UpdateNotificationChannelDelivery(channel.ID, status, err.Error()); uerr != nil {
				slog.Error("notify: failed to record delivery status", "err", uerr)
			}
			continue
		}
		sent++
		if uerr := model.UpdateNotificationChannelDelivery(channel.ID, "ok", ""); uerr != nil {
			slog.Error("notify: failed to record delivery status", "err", uerr)
		}
	}
	if sent > 0 {
		slog.Info("notify: delivered", "event", event, "channels", sent)
	}
}

// PlanEvent is the notification payload for change-plan lifecycle events.
type PlanEvent struct {
	PlanID      uint
	Status      string
	Description string
	Creator     string
	Approver    string
	Detail      string // optional: per-step outcome summary

	// Blast-radius summary rendered into every rich layout.
	RiskLevel        string
	AffectedGPUCount int
	Namespaces       []string
	Nodes            []string
	RiskReasons      []string

	// DetailURL overrides the auto-derived deep link; when empty it is built
	// from common.ExternalURL.
	DetailURL string
}

// PlanDetailPath is the UI route that opens a plan's approval detail page.
func PlanDetailPath(planID uint) string {
	return fmt.Sprintf("/change-plans?planId=%d", planID)
}

// DispatchPlanEvent routes a change-plan lifecycle event to subscribed
// channels with a human-readable title and body plus the structured metadata
// rich channel layouts render.
func DispatchPlanEvent(event string, e PlanEvent) {
	DispatchMessage(event, buildPlanMessage(event, e))
}

// buildPlanMessage renders a PlanEvent into the channel-neutral Message:
// a markdown-flavored body every channel can show, plus the metadata fields
// used by the rich layouts (card, blocks, structured webhook).
func buildPlanMessage(event string, e PlanEvent) Message {
	var title string
	switch event {
	case EventPlanPending:
		title = "变更计划待审批"
	case EventPlanApproved:
		title = "变更计划已通过"
	case EventPlanRejected:
		title = "变更计划已驳回"
	case EventPlanApplied:
		title = "变更计划执行成功"
	case EventPlanFailed:
		title = "变更计划执行失败"
	default:
		title = "变更计划更新"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "**%s** #%d\n%s", title, e.PlanID, e.Description)
	if e.Creator != "" {
		fmt.Fprintf(&b, "\n创建者: %s", e.Creator)
	}
	if e.Approver != "" {
		fmt.Fprintf(&b, "\n审批人: %s", e.Approver)
	}
	if e.Status != "" {
		fmt.Fprintf(&b, "\n状态: %s", e.Status)
	}
	if e.RiskLevel != "" {
		fmt.Fprintf(&b, "\n风险等级: %s", riskBadge(e.RiskLevel))
	}
	if e.AffectedGPUCount > 0 {
		fmt.Fprintf(&b, "\n受影响 GPU: %d 卡", e.AffectedGPUCount)
	}
	if len(e.Namespaces) > 0 {
		fmt.Fprintf(&b, "\n命名空间: %s", strings.Join(e.Namespaces, "、"))
	}
	if len(e.Nodes) > 0 {
		fmt.Fprintf(&b, "\n节点: %s", strings.Join(e.Nodes, "、"))
	}
	if len(e.RiskReasons) > 0 {
		b.WriteString("\n风险原因:")
		for _, reason := range e.RiskReasons {
			fmt.Fprintf(&b, "\n- %s", reason)
		}
	}
	if e.Detail != "" {
		fmt.Fprintf(&b, "\n%s", e.Detail)
	}

	msg := Message{
		Title:            fmt.Sprintf("%s #%d", title, e.PlanID),
		Text:             b.String(),
		Event:            event,
		PlanID:           e.PlanID,
		RiskLevel:        e.RiskLevel,
		AffectedGPUCount: e.AffectedGPUCount,
		Namespaces:       e.Namespaces,
		Nodes:            e.Nodes,
		RiskReasons:      e.RiskReasons,
		Approver:         e.Approver,
		DetailPath:       PlanDetailPath(e.PlanID),
	}
	// The deep link only becomes clickable metadata when it is an absolute
	// http(s) URL; otherwise receivers see the relative path as a hint.
	detailURL := e.DetailURL
	if detailURL == "" && common.ExternalURL != "" {
		detailURL = strings.TrimRight(common.ExternalURL, "/") + PlanDetailPath(e.PlanID)
	}
	if isHTTPURL(detailURL) {
		msg.DetailURL = detailURL
	}
	return msg
}
