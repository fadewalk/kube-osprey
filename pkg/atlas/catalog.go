// Package atlas links KubeOsprey to the AI Infra Atlas landscape. It embeds
// the public 7-layer / 69-component catalog and matches it against what is
// actually installed in a cluster, so the map becomes a live landing checklist
// instead of a static poster.
package atlas

import (
	_ "embed"
	"encoding/json"
)

//go:embed catalog.json
var catalogJSON []byte

const (
	// SourceURL is the canonical Atlas site.
	SourceURL = "https://fadewalk.github.io/ai-infra-atlas/"
)

// Component is one catalog entry from AI Infra Atlas.
type Component struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Layer       string   `json:"layer"`
	Tags        []string `json:"tags"`
	Rel         string   `json:"rel"`
	Org         string   `json:"org"`
	Description string   `json:"description"`
	Why         string   `json:"why"`
	Hot         bool     `json:"hot"`
	Link        string   `json:"link,omitempty"`
	LinkText    string   `json:"linkText,omitempty"`
	Doc         string   `json:"doc,omitempty"`
	DocText     string   `json:"docText,omitempty"`
}

// Catalog is the embedded snapshot of the AI Infra Atlas dataset.
type Catalog struct {
	Version    string      `json:"version"`
	Source     string      `json:"source"`
	Components []Component `json:"components"`
}

// LayerInfo describes one Atlas layer and its topic link.
type LayerInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TopicURL    string `json:"topicUrl"`
	TopicLabel  string `json:"topicLabel"`
	ExtraURL    string `json:"extraUrl,omitempty"`
	ExtraLabel  string `json:"extraLabel,omitempty"`
}

var layerInfos = []LayerInfo{
	{
		ID: "L1", Name: "算力与设备",
		Description: "GPU 怎么被发现、切开、分配给训练与推理 Pod。",
		TopicURL:    SourceURL + "gpu.html", TopicLabel: "一块 GPU 怎么被 K8s 用起来",
	},
	{
		ID: "L2", Name: "队列与调度",
		Description: "谁先拿到卡、等多久、是否整组一起上。",
		TopicURL:    SourceURL + "scheduling.html", TopicLabel: "调度是三道闸门",
	},
	{
		ID: "L3", Name: "训练编排",
		Description: "把 N 个 Pod 编排成一个可恢复的训练作业。",
		TopicURL:    SourceURL + "training.html", TopicLabel: "一个 TrainJob 的完整生命周期",
	},
	{
		ID: "L4", Name: "推理服务",
		Description: "把权重变成能扛流量的在线服务，控制延迟与成本。",
		TopicURL:    SourceURL + "inference.html", TopicLabel: "一个请求穿过推理栈的 7 跳",
	},
	{
		ID: "L5", Name: "数据与存储",
		Description: "让 GPU 不因为等数据而空转：存储、缓存、版本与血缘。",
		TopicURL:    SourceURL + "data.html", TopicLabel: "数据与训练供给链",
	},
	{
		ID: "L6", Name: "高速网络",
		Description: "让多机多卡、存储与推理 KV 看起来像一台机器。",
		TopicURL:    SourceURL + "platform.html", TopicLabel: "数据、网络、观测三层底座",
	},
	{
		ID: "L7", Name: "平台与观测 + GitOps",
		Description: "发布、指标、日志、成本与回滚：平台的控制面与观测面。",
		TopicURL:    SourceURL + "platform.html", TopicLabel: "平台与观测",
		ExtraURL: SourceURL + "gitops.html", ExtraLabel: "GitOps 与 Argo CD",
	},
}

var catalog = mustLoadCatalog()

func mustLoadCatalog() Catalog {
	var c Catalog
	if err := json.Unmarshal(catalogJSON, &c); err != nil {
		panic("atlas: invalid embedded catalog.json: " + err.Error())
	}
	if c.Source == "" {
		c.Source = SourceURL
	}
	return c
}

// CatalogSnapshot returns a copy of the embedded catalog.
func CatalogSnapshot() Catalog {
	out := catalog
	out.Components = append([]Component(nil), catalog.Components...)
	return out
}

// Layers returns a copy of the layer metadata in display order.
func Layers() []LayerInfo {
	return append([]LayerInfo(nil), layerInfos...)
}

func layerByID(id string) LayerInfo {
	for _, l := range layerInfos {
		if l.ID == id {
			return l
		}
	}
	return LayerInfo{ID: id}
}
