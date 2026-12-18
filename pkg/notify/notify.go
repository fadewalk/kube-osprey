// Package notify delivers notification messages to outbound webhook-style
// channels (DingTalk, WeCom, Feishu, Slack or a generic JSON receiver).
package notify

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

const httpClientTimeout = 10 * time.Second

// wecomContentLimit keeps WeCom bot markdown under the 4096-byte cap with a
// margin for JSON overhead; truncation is rune-safe.
const wecomContentLimit = 4000

var client = &http.Client{Timeout: httpClientTimeout}

// Message is what a channel receives, formatted per channel type on send.
// Title and Text are the plain-text form every channel can render. When the
// change-plan metadata below is present (PlanID > 0), channels that support
// rich layouts upgrade the payload: Feishu sends an interactive card, Slack
// sends blocks, DingTalk/WeCom send structured markdown with a deep link,
// and the generic webhook gains optional metadata keys on top of
// {title, text}.
type Message struct {
	Title string
	Text  string

	// Optional change-plan metadata; PlanID > 0 marks the message as
	// plan-structured.
	Event            string   // lifecycle event kind (plan_pending, ...)
	PlanID           uint     // change plan id
	RiskLevel        string   // blast-radius risk level (low/medium/high/critical)
	AffectedGPUCount int      // GPUs touched by the plan
	Namespaces       []string // affected namespaces
	Nodes            []string // affected nodes
	RiskReasons      []string // why the plan carries its risk level
	Approver         string   // who approved or rejected
	// DetailURL is an absolute http(s) deep link to the plan in the UI; it is
	// only rendered as buttons/links when it validates.
	DetailURL string
	// DetailPath is the relative UI path used as a plain-text hint when no
	// absolute URL could be built.
	DetailPath string
}

// hasPlanMeta reports whether the message carries change-plan metadata and
// should be rendered as a rich card instead of plain text.
func (m Message) hasPlanMeta() bool { return m.PlanID > 0 }

// Send posts the message to the channel endpoint, applying the
// channel-type-specific payload format and signing scheme.
func Send(channel model.NotificationChannel, msg Message) error {
	payload, endpoint, err := formatPayload(channel, msg)
	if err != nil {
		return err
	}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}
	return nil
}

func formatPayload(channel model.NotificationChannel, msg Message) ([]byte, string, error) {
	channelType := strings.ToLower(channel.Type)
	secret := channel.Secret
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		text = msg.Title
	}

	var body map[string]any
	switch channelType {
	case "dingtalk":
		body = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"title": msg.Title, "text": withDetailLink(msg, text)},
		}
	case "wecom":
		// WeCom bot content is capped at 4096 bytes.
		body = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"content": truncateUTF8(withDetailLink(msg, text), wecomContentLimit)},
		}
	case "feishu":
		if msg.hasPlanMeta() {
			body = feishuCard(msg, text)
		} else {
			body = map[string]any{
				"msg_type": "text",
				"content":  map[string]string{"text": text},
			}
		}
	case "slack":
		body = slackPayload(msg, text)
	case "webhook":
		body = webhookPayload(msg, text)
	default:
		return nil, "", fmt.Errorf("unknown notification channel type %q", channelType)
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	endpoint := channel.Endpoint

	// Outbound signing schemes, applied after the payload is built.
	switch channelType {
	case "dingtalk":
		if secret != "" {
			timestamp := fmt.Sprint(time.Now().UnixMilli())
			sign := signDingTalk(timestamp, string(secret))
			sep := "?"
			if strings.Contains(endpoint, "?") {
				sep = "&"
			}
			endpoint += sep + "timestamp=" + url.QueryEscape(timestamp) + "&sign=" + url.QueryEscape(sign)
		}
	case "feishu":
		if secret != "" {
			timestamp := fmt.Sprint(time.Now().Unix())
			// Feishu: sign = base64(HMAC-SHA256(key = timestamp+"\n"+secret, data = ""))
			mac := hmac.New(sha256.New, []byte(timestamp+"\n"+string(secret)))
			mac.Write([]byte(""))
			body["timestamp"] = timestamp
			body["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
			if encoded, err = json.Marshal(body); err != nil {
				return nil, "", err
			}
		}
	}
	return encoded, endpoint, nil
}

// withDetailLink appends the plan deep link (or the relative-path hint when
// no absolute URL is available) to a markdown body.
func withDetailLink(msg Message, text string) string {
	if !msg.hasPlanMeta() {
		return text
	}
	switch {
	case isHTTPURL(msg.DetailURL):
		return text + "\n\n[" + detailLinkLabel + "](" + msg.DetailURL + ")"
	case msg.DetailPath != "":
		return text + "\n\n详情路径: " + msg.DetailPath + "（未配置 KUBE_OSPREY_EXTERNAL_URL，无法生成直达链接）"
	default:
		return text
	}
}

const detailLinkLabel = "查看与审批变更单"

// feishuCard renders a plan message as a Feishu interactive card with a
// risk-colored header, impact fields and an optional deep-link button.
func feishuCard(msg Message, text string) map[string]any {
	elements := []any{
		map[string]any{
			"tag":  "div",
			"text": map[string]any{"tag": "lark_md", "content": text},
		},
	}
	if fields := feishuImpactFields(msg); len(fields) > 0 {
		elements = append(elements, map[string]any{"tag": "div", "fields": fields})
	}
	if len(msg.RiskReasons) > 0 {
		reasons := make([]string, 0, len(msg.RiskReasons))
		for _, r := range msg.RiskReasons {
			reasons = append(reasons, "- "+r)
		}
		elements = append(elements, map[string]any{
			"tag":  "div",
			"text": map[string]any{"tag": "lark_md", "content": "**风险原因**\n" + strings.Join(reasons, "\n")},
		})
	}
	// Only a validated absolute URL may become a card button; a relative
	// path would make Feishu reject the whole card.
	if isHTTPURL(msg.DetailURL) {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []any{map[string]any{
				"tag":  "button",
				"text": map[string]any{"tag": "plain_text", "content": detailLinkLabel},
				"type": "primary",
				"url":  msg.DetailURL,
			}},
		})
	} else if msg.DetailPath != "" {
		elements = append(elements, map[string]any{
			"tag":  "div",
			"text": map[string]any{"tag": "lark_md", "content": "详情路径: " + msg.DetailPath + "（未配置 KUBE_OSPREY_EXTERNAL_URL，无法生成直达链接）"},
		})
	}
	elements = append(elements,
		map[string]any{"tag": "hr"},
		map[string]any{
			"tag":      "note",
			"elements": []any{map[string]any{"tag": "plain_text", "content": "KubeOsprey 变更审批通知"}},
		},
	)
	return map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"config": map[string]any{"wide_screen_mode": true},
			"header": map[string]any{
				"title":    map[string]any{"tag": "plain_text", "content": msg.Title},
				"template": planCardTemplate(msg),
			},
			"elements": elements,
		},
	}
}

func feishuImpactFields(msg Message) []any {
	field := func(name, value string) map[string]any {
		return map[string]any{
			"is_short": true,
			"text":     map[string]any{"tag": "lark_md", "content": "**" + name + "**\n" + value},
		}
	}
	var fields []any
	if msg.RiskLevel != "" {
		fields = append(fields, field("风险等级", riskBadge(msg.RiskLevel)))
	}
	if msg.Approver != "" {
		fields = append(fields, field("审批人", msg.Approver))
	}
	if msg.AffectedGPUCount > 0 {
		fields = append(fields, field("受影响 GPU", strconv.Itoa(msg.AffectedGPUCount)+" 卡"))
	}
	if len(msg.Namespaces) > 0 {
		fields = append(fields, field("命名空间", strings.Join(msg.Namespaces, "、")))
	}
	if len(msg.Nodes) > 0 {
		fields = append(fields, field("节点", strings.Join(msg.Nodes, "、")))
	}
	return fields
}

// planCardTemplate maps the plan outcome / risk level onto the Feishu card
// header color templates red / orange / blue / green.
func planCardTemplate(msg Message) string {
	switch msg.Event {
	case EventPlanApplied:
		return "green"
	case EventPlanFailed:
		return "red"
	case EventPlanRejected:
		return "orange"
	}
	switch strings.ToLower(msg.RiskLevel) {
	case "critical", "high":
		return "red"
	case "medium":
		return "orange"
	default:
		return "blue"
	}
}

// slackPayload renders a plan message as Slack blocks with a plain-text
// fallback; simple messages stay {"text": ...}.
func slackPayload(msg Message, text string) map[string]any {
	if !msg.hasPlanMeta() {
		return map[string]any{"text": text}
	}
	blocks := []any{
		map[string]any{
			"type": "header",
			"text": map[string]any{"type": "plain_text", "text": msg.Title},
		},
		map[string]any{
			"type": "section",
			"text": map[string]any{"type": "mrkdwn", "text": text},
		},
	}
	if fields := slackImpactFields(msg); len(fields) > 0 {
		blocks = append(blocks, map[string]any{"type": "section", "fields": fields})
	}
	// Slack button urls must be absolute http(s); the relative path degrades
	// to a context note.
	if isHTTPURL(msg.DetailURL) {
		blocks = append(blocks, map[string]any{
			"type": "actions",
			"elements": []any{map[string]any{
				"type":  "button",
				"text":  map[string]any{"type": "plain_text", "text": detailLinkLabel},
				"url":   msg.DetailURL,
				"style": "primary",
			}},
		})
	} else if msg.DetailPath != "" {
		blocks = append(blocks, map[string]any{
			"type": "context",
			"elements": []any{map[string]any{
				"type": "mrkdwn",
				"text": "详情路径: " + msg.DetailPath + "（未配置 KUBE_OSPREY_EXTERNAL_URL，无法生成直达链接）",
			}},
		})
	}
	return map[string]any{"text": text, "blocks": blocks}
}

func slackImpactFields(msg Message) []any {
	field := func(name, value string) map[string]any {
		return map[string]any{"type": "mrkdwn", "text": "*" + name + "*\n" + value}
	}
	var fields []any
	if msg.RiskLevel != "" {
		fields = append(fields, field("风险等级", riskBadge(msg.RiskLevel)))
	}
	if msg.Approver != "" {
		fields = append(fields, field("审批人", msg.Approver))
	}
	if msg.AffectedGPUCount > 0 {
		fields = append(fields, field("受影响 GPU", strconv.Itoa(msg.AffectedGPUCount)+" 卡"))
	}
	if len(msg.Namespaces) > 0 {
		fields = append(fields, field("命名空间", strings.Join(msg.Namespaces, "、")))
	}
	if len(msg.Nodes) > 0 {
		fields = append(fields, field("节点", strings.Join(msg.Nodes, "、")))
	}
	return fields
}

// webhookPayload keeps the {title, text} contract and attaches optional plan
// metadata keys for receivers that understand them.
func webhookPayload(msg Message, text string) map[string]any {
	body := map[string]any{"title": msg.Title, "text": text}
	if !msg.hasPlanMeta() {
		return body
	}
	body["planId"] = msg.PlanID
	body["event"] = msg.Event
	if msg.RiskLevel != "" {
		body["riskLevel"] = msg.RiskLevel
	}
	if msg.AffectedGPUCount > 0 {
		body["affectedGpuCount"] = msg.AffectedGPUCount
	}
	if isHTTPURL(msg.DetailURL) {
		body["detailUrl"] = msg.DetailURL
	}
	blastRadius := map[string]any{}
	if len(msg.Namespaces) > 0 {
		blastRadius["namespaces"] = msg.Namespaces
	}
	if len(msg.Nodes) > 0 {
		blastRadius["nodes"] = msg.Nodes
	}
	if len(msg.RiskReasons) > 0 {
		blastRadius["riskReasons"] = msg.RiskReasons
	}
	if msg.AffectedGPUCount > 0 {
		blastRadius["affectedGpuCount"] = msg.AffectedGPUCount
	}
	if len(blastRadius) > 0 {
		body["blastRadius"] = blastRadius
	}
	return body
}

// riskBadge renders a risk level with its Chinese label.
func riskBadge(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "critical":
		return "极高（critical）"
	case "high":
		return "高（high）"
	case "medium":
		return "中（medium）"
	case "low":
		return "低（low）"
	case "":
		return ""
	default:
		return level
	}
}

// isHTTPURL reports whether s is an absolute http/https URL, the only form
// accepted by Feishu card buttons and Slack action links.
func isHTTPURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// truncateUTF8 caps s at limit bytes without splitting a rune, marking the
// cut with an ellipsis.
func truncateUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	const ellipsis = "…"
	cut := limit
	// Back off to a rune boundary so we never slice mid-rune.
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	// Reserve room for the ellipsis, staying on a rune boundary.
	if cut > len(ellipsis) {
		cut -= len(ellipsis)
		for cut > 0 && (s[cut]&0xC0) == 0x80 {
			cut--
		}
	}
	return s[:cut] + ellipsis
}

func signDingTalk(timestamp, secret string) string {
	// DingTalk: sign = base64(HMAC-SHA256(key = secret, data = timestamp+"\n"+secret))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
