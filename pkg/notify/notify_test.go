package notify

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fadewalk/kube-osprey/pkg/model"
)

func planMetaMessage() Message {
	return Message{
		Title:            "变更计划待审批 #12",
		Text:             "**变更计划待审批** #12\n重启 GPU 节点",
		Event:            EventPlanPending,
		PlanID:           12,
		RiskLevel:        "high",
		AffectedGPUCount: 8,
		Namespaces:       []string{"default", "kube-system"},
		Nodes:            []string{"gpu-node-1"},
		RiskReasons:      []string{"drain_node performs a node-level operation", "destructive change spans 2 namespaces"},
		Approver:         "human",
		DetailURL:        "https://osprey.example.com/change-plans?planId=12",
		DetailPath:       "/change-plans?planId=12",
	}
}

func plainMessage() Message {
	return Message{Title: "KubeOsprey 通知测试", Text: "这是一条测试通知。"}
}

func formatJSON(t *testing.T, channelType string, msg Message) map[string]any {
	t.Helper()
	payload, _, err := formatPayload(model.NotificationChannel{Type: channelType, Endpoint: "https://hook.example.com"}, msg)
	if err != nil {
		t.Fatalf("formatPayload(%s): %v", channelType, err)
	}
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("formatPayload(%s) produced invalid JSON: %v", channelType, err)
	}
	return body
}

// cardElements returns the feishu interactive card elements list.
func cardElements(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	card, ok := body["card"].(map[string]any)
	if !ok {
		t.Fatalf("payload has no card object: %v", body)
	}
	if template, _ := card["header"].(map[string]any)["template"].(string); template == "" {
		t.Fatal("card header has no template color")
	}
	raw, ok := card["elements"].([]any)
	if !ok {
		t.Fatal("card has no elements")
	}
	elements := make([]map[string]any, 0, len(raw))
	for _, e := range raw {
		if m, ok := e.(map[string]any); ok {
			elements = append(elements, m)
		}
	}
	return elements
}

func findTagged(elements []map[string]any, tag string) map[string]any {
	for _, e := range elements {
		if e["tag"] == tag {
			return e
		}
	}
	return nil
}

func elementText(e map[string]any) string {
	if e == nil {
		return ""
	}
	if text, ok := e["text"].(map[string]any); ok {
		content, _ := text["content"].(string)
		return content
	}
	return ""
}

func TestFormatPayloadFeishuPlainTextWithoutMetadata(t *testing.T) {
	body := formatJSON(t, "feishu", plainMessage())
	if body["msg_type"] != "text" {
		t.Fatalf("msg_type = %v, want text", body["msg_type"])
	}
	if _, hasCard := body["card"]; hasCard {
		t.Fatal("plain message must not render an interactive card")
	}
}

func TestFormatPayloadFeishuCardWithValidDetailURL(t *testing.T) {
	msg := planMetaMessage()
	body := formatJSON(t, "feishu", msg)
	if body["msg_type"] != "interactive" {
		t.Fatalf("msg_type = %v, want interactive", body["msg_type"])
	}
	card := body["card"].(map[string]any)
	header := card["header"].(map[string]any)
	if header["template"] != "red" {
		t.Fatalf("header template = %v, want red for high risk", header["template"])
	}
	if title, _ := header["title"].(map[string]any)["content"].(string); title != msg.Title {
		t.Fatalf("header title = %q, want %q", title, msg.Title)
	}
	elements := cardElements(t, body)
	action := findTagged(elements, "action")
	if action == nil {
		t.Fatal("card must contain an action element with the detail button")
	}
	buttons, _ := action["actions"].([]any)
	if len(buttons) != 1 {
		t.Fatalf("actions = %v, want exactly one button", action["actions"])
	}
	button, _ := buttons[0].(map[string]any)
	if button["url"] != msg.DetailURL {
		t.Fatalf("button url = %v, want %v", button["url"], msg.DetailURL)
	}
	if buttonText, _ := button["text"].(map[string]any)["content"].(string); buttonText != detailLinkLabel {
		t.Fatalf("button label = %q, want %q", buttonText, detailLinkLabel)
	}
	// The impact fields and risk reasons must be present somewhere in the card.
	var all strings.Builder
	for _, e := range elements {
		all.WriteString(elementText(e))
		if raw, err := json.Marshal(e); err == nil {
			all.WriteString(string(raw))
		}
	}
	joined := all.String()
	for _, want := range []string{"风险等级", "高（high）", "受影响 GPU", "8 卡", "default、kube-system", "gpu-node-1", "风险原因", "drain_node"} {
		if !strings.Contains(joined, want) {
			t.Errorf("card content missing %q", want)
		}
	}
}

func TestFormatPayloadFeishuCardWithoutValidURL(t *testing.T) {
	cases := []struct{ name, url string }{
		{"empty url", ""},
		{"relative", "/change-plans?planId=12"},
		{"wrong scheme", "ftp://osprey.example.com/change-plans?planId=12"},
	}
	for _, tc := range cases {
		msg := planMetaMessage()
		msg.DetailURL = tc.url
		body := formatJSON(t, "feishu", msg)
		if body["msg_type"] != "interactive" {
			t.Fatalf("%s: msg_type = %v, want interactive", tc.name, body["msg_type"])
		}
		elements := cardElements(t, body)
		if action := findTagged(elements, "action"); action != nil {
			t.Errorf("%s: card must not contain a button action", tc.name)
		}
		hint := false
		for _, e := range elements {
			if strings.Contains(elementText(e), msg.DetailPath) {
				hint = true
			}
		}
		if !hint {
			t.Errorf("%s: card must fall back to the relative detail path hint", tc.name)
		}
	}
}

func TestFormatPayloadFeishuCardRiskColors(t *testing.T) {
	cases := map[string]string{
		"critical": "red",
		"high":     "red",
		"medium":   "orange",
		"low":      "blue",
		"":         "blue",
	}
	for risk, want := range cases {
		msg := planMetaMessage()
		msg.RiskLevel = risk
		body := formatJSON(t, "feishu", msg)
		template := body["card"].(map[string]any)["header"].(map[string]any)["template"]
		if template != want {
			t.Errorf("risk %q: template = %v, want %v", risk, template, want)
		}
	}
	for event, want := range map[string]string{
		EventPlanApplied:  "green",
		EventPlanFailed:   "red",
		EventPlanRejected: "orange",
	} {
		msg := planMetaMessage()
		msg.Event = event
		body := formatJSON(t, "feishu", msg)
		template := body["card"].(map[string]any)["header"].(map[string]any)["template"]
		if template != want {
			t.Errorf("event %q: template = %v, want %v", event, template, want)
		}
	}
}

func TestFormatPayloadFeishuSignedCardStaysInteractive(t *testing.T) {
	msg := planMetaMessage()
	payload, _, err := formatPayload(model.NotificationChannel{
		Type: "feishu", Endpoint: "https://open.feishu.cn/hook/x", Secret: "s3cret",
	}, msg)
	if err != nil {
		t.Fatalf("formatPayload: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["msg_type"] != "interactive" {
		t.Fatalf("msg_type = %v, want interactive even when signed", body["msg_type"])
	}
	if body["sign"] == nil || body["timestamp"] == nil {
		t.Fatal("signed feishu payload must carry timestamp and sign")
	}
	if _, hasCard := body["card"]; !hasCard {
		t.Fatal("signed feishu payload lost the card")
	}
}

func TestFormatPayloadSlackBlocks(t *testing.T) {
	msg := planMetaMessage()
	body := formatJSON(t, "slack", msg)
	blocks, _ := body["blocks"].([]any)
	if len(blocks) < 3 {
		t.Fatalf("blocks = %v, want header + section + actions", body["blocks"])
	}
	header, _ := blocks[0].(map[string]any)
	if header["type"] != "header" {
		t.Fatalf("first block type = %v, want header", header["type"])
	}
	section, _ := blocks[1].(map[string]any)
	if section["type"] != "section" {
		t.Fatalf("second block type = %v, want section", section["type"])
	}
	// Fallback text must stay for clients that ignore blocks.
	if body["text"] != msg.Text {
		t.Fatalf("fallback text = %v", body["text"])
	}
	// Last block is the actions block with the deep-link button.
	actions, _ := blocks[len(blocks)-1].(map[string]any)
	if actions["type"] != "actions" {
		t.Fatalf("last block type = %v, want actions", actions["type"])
	}
	btn, _ := actions["elements"].([]any)[0].(map[string]any)
	if btn["url"] != msg.DetailURL {
		t.Fatalf("button url = %v, want %v", btn["url"], msg.DetailURL)
	}
}

func TestFormatPayloadSlackWithoutMetadataAndURL(t *testing.T) {
	body := formatJSON(t, "slack", plainMessage())
	if _, hasBlocks := body["blocks"]; hasBlocks {
		t.Fatal("plain message must not carry blocks")
	}
	if body["text"] != plainMessage().Text {
		t.Fatalf("text = %v", body["text"])
	}

	msg := planMetaMessage()
	msg.DetailURL = ""
	body = formatJSON(t, "slack", msg)
	blocks, _ := body["blocks"].([]any)
	var sawContext bool
	for _, b := range blocks {
		block, _ := b.(map[string]any)
		if block["type"] == "actions" {
			t.Fatal("relative detail path must not become a Slack actions button")
		}
		if block["type"] == "context" {
			sawContext = true
		}
	}
	if !sawContext {
		t.Fatal("expected a context block carrying the relative detail path hint")
	}
}

func TestFormatPayloadDingTalkMarkdown(t *testing.T) {
	// DingTalk renders the structured plan as markdown, so drive the real
	// production path: buildPlanMessage -> formatPayload.
	setExternalURL(t, "https://osprey.example.com")
	msg := buildPlanMessage(EventPlanPending, PlanEvent{
		PlanID:           12,
		Description:      "重启 GPU 节点",
		Creator:          "agent",
		RiskLevel:        "high",
		AffectedGPUCount: 8,
		Namespaces:       []string{"default", "kube-system"},
		Nodes:            []string{"gpu-node-1"},
		RiskReasons:      []string{"drain_node performs a node-level operation"},
	})
	body := formatJSON(t, "dingtalk", msg)
	md, _ := body["markdown"].(map[string]any)
	if md["title"] != msg.Title {
		t.Fatalf("markdown title = %v", md["title"])
	}
	text, _ := md["text"].(string)
	if !strings.Contains(text, "[查看与审批变更单]("+msg.DetailURL+")") {
		t.Fatalf("dingtalk markdown missing detail link: %q", text)
	}
	for _, want := range []string{"风险等级", "受影响 GPU: 8 卡", "命名空间: default、kube-system", "节点: gpu-node-1", "风险原因", "- drain_node"} {
		if !strings.Contains(text, want) {
			t.Errorf("dingtalk markdown missing %q", want)
		}
	}

	msg.DetailURL = ""
	body = formatJSON(t, "dingtalk", msg)
	text, _ = body["markdown"].(map[string]any)["text"].(string)
	if strings.Contains(text, "](http") {
		t.Errorf("relative path must not render as a link: %q", text)
	}
	if !strings.Contains(text, "详情路径: "+msg.DetailPath) {
		t.Errorf("dingtalk markdown missing relative path hint: %q", text)
	}
}

func TestFormatPayloadWeComMarkdownTruncation(t *testing.T) {
	msg := planMetaMessage()
	msg.Text = strings.Repeat("长", 3000) + strings.Repeat("a", 2000)
	body := formatJSON(t, "wecom", msg)
	content, _ := body["markdown"].(map[string]any)["content"].(string)
	if len(content) > 4096 {
		t.Fatalf("wecom content is %d bytes, exceeds the 4096 cap", len(content))
	}
	if !utf8.ValidString(content) {
		t.Fatal("wecom content truncation split a rune")
	}
	if !strings.HasSuffix(content, "…") {
		t.Errorf("truncated content should end with an ellipsis: %q", content[len(content)-10:])
	}
}

func TestFormatPayloadWebhookMetadata(t *testing.T) {
	msg := planMetaMessage()
	body := formatJSON(t, "webhook", msg)
	if body["title"] != msg.Title || body["text"] != msg.Text {
		t.Fatalf("webhook body lost {title, text}: %v", body)
	}
	if body["planId"] != float64(12) {
		t.Fatalf("planId = %v", body["planId"])
	}
	if body["event"] != EventPlanPending {
		t.Fatalf("event = %v", body["event"])
	}
	if body["riskLevel"] != "high" {
		t.Fatalf("riskLevel = %v", body["riskLevel"])
	}
	if body["affectedGpuCount"] != float64(8) {
		t.Fatalf("affectedGpuCount = %v", body["affectedGpuCount"])
	}
	if body["detailUrl"] != msg.DetailURL {
		t.Fatalf("detailUrl = %v", body["detailUrl"])
	}
	blast, _ := body["blastRadius"].(map[string]any)
	if blast == nil {
		t.Fatalf("blastRadius missing: %v", body)
	}
	ns, _ := blast["namespaces"].([]any)
	if len(ns) != 2 || ns[0] != "default" {
		t.Fatalf("blastRadius.namespaces = %v", blast["namespaces"])
	}
	nodes, _ := blast["nodes"].([]any)
	if len(nodes) != 1 || nodes[0] != "gpu-node-1" {
		t.Fatalf("blastRadius.nodes = %v", blast["nodes"])
	}
	reasons, _ := blast["riskReasons"].([]any)
	if len(reasons) != 2 {
		t.Fatalf("blastRadius.riskReasons = %v", blast["riskReasons"])
	}
}

func TestFormatPayloadWebhookStaysMinimalWithoutMetadata(t *testing.T) {
	body := formatJSON(t, "webhook", plainMessage())
	if len(body) != 2 {
		t.Fatalf("plain webhook body must keep only {title, text}, got %v", body)
	}
}

func TestFormatPayloadUnknownChannelType(t *testing.T) {
	if _, _, err := formatPayload(model.NotificationChannel{Type: "carrier-pigeon"}, plainMessage()); err == nil {
		t.Fatal("unknown channel type must be rejected")
	}
}

func TestTruncateUTF8(t *testing.T) {
	if got := truncateUTF8("abcdef", 10); got != "abcdef" {
		t.Fatalf("short string altered: %q", got)
	}
	got := truncateUTF8(strings.Repeat("汉", 2000), 4000)
	if len(got) > 4000 || !utf8.ValidString(got) {
		t.Fatalf("bad truncation: %d bytes, valid=%v", len(got), utf8.ValidString(got))
	}
}
