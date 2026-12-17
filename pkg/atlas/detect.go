package atlas

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

// Evidence records why a component was considered detected.
type Evidence struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Detail    string `json:"detail,omitempty"`
}

// ComponentStatus is a catalog component enriched with live cluster evidence.
type ComponentStatus struct {
	Component
	Status        string     `json:"status"` // detected | not_found | unknown
	Health        string     `json:"health"` // healthy | degraded | unknown
	Evidence      []Evidence `json:"evidence,omitempty"`
	DetectionHint string     `json:"detectionHint,omitempty"`
}

// LayerStatus groups component statuses by Atlas layer.
type LayerStatus struct {
	LayerInfo
	Components  []ComponentStatus `json:"components"`
	Total       int               `json:"total"`
	Detected    int               `json:"detected"`
	HotTotal    int               `json:"hotTotal"`
	HotDetected int               `json:"hotDetected"`
}

// StackSummary rolls up detection coverage for the cluster.
type StackSummary struct {
	Total         int `json:"total"`
	Detected      int `json:"detected"`
	NotFound      int `json:"notFound"`
	Unknown       int `json:"unknown"`
	HotTotal      int `json:"hotTotal"`
	HotDetected   int `json:"hotDetected"`
	LayersCovered int `json:"layersCovered"`
	GPUNodes      int `json:"gpuNodes"`
	Nodes         int `json:"nodes"`
	Workloads     int `json:"workloads"`
	CRDs          int `json:"crds"`
	GPUResources  int `json:"gpuResources"`
}

// Recommendation points at a layer gap with Atlas reading material.
type Recommendation struct {
	Layer        string   `json:"layer"`
	LayerName    string   `json:"layerName"`
	Title        string   `json:"title"`
	Detail       string   `json:"detail"`
	Missing      []string `json:"missing"`
	ComponentIDs []string `json:"componentIds"`
	TopicURL     string   `json:"topicUrl"`
}

// StackReport is the payload of GET /ai-infra/stack.
type StackReport struct {
	CatalogVersion  string           `json:"catalogVersion"`
	AtlasURL        string           `json:"atlasUrl"`
	Cluster         string           `json:"cluster"`
	ScannedAt       time.Time        `json:"scannedAt"`
	Partial         bool             `json:"partial"`
	Notes           []string         `json:"notes,omitempty"`
	Summary         StackSummary     `json:"summary"`
	Layers          []LayerStatus    `json:"layers"`
	Recommendations []Recommendation `json:"recommendations"`
}

type workloadInfo struct {
	Kind      string
	Namespace string
	Name      string
	Images    []string
	Ready     int32
	Desired   int32
}

type inventory struct {
	crds           map[string]bool
	crdGroups      map[string]bool
	workloads      []workloadInfo
	nodeCount      int
	gpuNodes       int
	nodeResources  map[string]int
	nodeLabels     map[string]int
	csiDrivers     []string
	promConfigured bool
	partial        bool
	notes          []string
}

type workloadPattern struct {
	Kind              string
	NamespaceContains string
	NameContains      []string
	ImageContains     []string
	NamespaceEquals   string
}

type detectRule struct {
	Always             bool
	CRDNames           []string
	CRDGroup           []string
	CRDGroupContains   string
	CRDNameContains    string
	Workloads          []workloadPattern
	NodeResources      []string
	NodeResourcePrefix []string
	NodeLabelPrefix    []string
	NodeLabelEquals    []string
	CSIDriver          bool
	PromConfigured     bool
	Soft               bool
}

var manualHints = map[string]string{
	"dra":         "检查集群是否启用 resource.k8s.io 的 DeviceClass / ResourceSlice（K8s 1.34+ 或启用 DRA feature gate）",
	"timeslicing": "检查 NVIDIA device plugin 或 GPU Operator 的 time-slicing ConfigMap",
	"nvfractions": "检查是否部署 GPU Fractioning Operator；也可用节点资源上报判断",
	"torchrun":    "作业运行时依赖，不在集群侧单独安装；在训练 Job 的启动命令中检查",
	"nccl":        "基础通信库，随 GPU Operator / 镜像提供；检查镜像内 nccl 版本或 NCCL RAS 日志",
	"deepspeed":   "训练框架依赖，通常打包在训练镜像中；检查镜像与作业启动命令",
	"gpudirect":   "节点/网络能力，需检查 GPU Operator、RDMA 共享设备与 NCCL 环境变量",
	"rdma":        "检查节点 rdma/ 资源、RDMA shared device plugin 与 NIC 型号",
	"registry":    "模型仓库可能是外部服务（Harbor / MLflow / HF Hub），检查集群内是否存在对应 Service",
	"hf":          "通常为外部服务，不要求在集群内部署；检查模型加载路径或 Endpoint",
	"nixl":        "检查推理/训练 Pod 镜像与 sidecar 是否包含 NIXL",
	"csi":         "检查集群是否存在 CSIDriver 对象（kubectl get csidrivers）",
}

var detectRules = map[string]detectRule{
	// L1 算力与设备
	"gpu-operator": {
		Workloads: []workloadPattern{
			{NameContains: []string{"gpu-operator"}},
			{ImageContains: []string{"gpu-operator"}},
		},
	},
	"device-plugin": {
		Workloads: []workloadPattern{
			{NameContains: []string{"device-plugin", "device_plugin"}},
			{ImageContains: []string{"k8s-device-plugin"}},
		},
		NodeResources: []string{"nvidia.com/gpu", "amd.com/gpu"},
	},
	"mig": {
		NodeLabelPrefix: []string{"nvidia.com/mig-", "nvidia.com/mig."},
		Soft:            true,
	},
	"hami": {
		Workloads: []workloadPattern{
			{NameContains: []string{"hami-scheduler", "hami-device-plugin", "hami-webhook"}},
			{ImageContains: []string{"hami"}},
		},
		CRDGroup: []string{"hami.io"},
	},
	"nvfractions": {
		Workloads: []workloadPattern{
			{NameContains: []string{"fractioning", "gpu-fraction"}},
			{ImageContains: []string{"nvfractions", "fractioning"}},
		},
		Soft: true,
	},
	"ascend": {
		NodeResourcePrefix: []string{"huawei.com/ascend"},
		Workloads: []workloadPattern{
			{NameContains: []string{"ascend-device-plugin", "ascend-driver"}},
		},
	},
	"nfd": {
		Workloads: []workloadPattern{
			{NameContains: []string{"node-feature-discovery", "nfd-master", "nfd-worker"}},
			{ImageContains: []string{"node-feature-discovery"}},
		},
	},
	"karpenter": {
		Workloads: []workloadPattern{
			{NameContains: []string{"karpenter"}},
			{ImageContains: []string{"karpenter"}},
		},
	},

	// L2 队列与调度
	"kube-scheduler": {Always: true},
	"kueue": {
		CRDGroup: []string{"kueue.x-k8s.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"kueue-controller-manager", "kueue"}},
		},
	},
	"volcano": {
		CRDGroup: []string{"volcano.sh", "scheduling.volcano.sh"},
		Workloads: []workloadPattern{
			{NameContains: []string{"volcano-scheduler", "volcano-controllers", "volcano-admission"}},
		},
	},
	"kai": {
		CRDGroup: []string{"scheduling.kai.scheduler", "kai.scheduler"},
		Workloads: []workloadPattern{
			{NameContains: []string{"kai-scheduler"}},
			{NamespaceEquals: "kai-scheduler"},
		},
	},
	"koordinator": {
		CRDGroup: []string{"scheduling.koordinator.sh", "koordinator.sh"},
		Workloads: []workloadPattern{
			{NameContains: []string{"koord-scheduler", "koordlet", "koord-controller-manager"}},
		},
	},
	"yunikorn": {
		Workloads: []workloadPattern{
			{NameContains: []string{"yunikorn"}},
			{ImageContains: []string{"yunikorn"}},
		},
	},
	"descheduler": {
		Workloads: []workloadPattern{
			{NameContains: []string{"descheduler"}},
			{ImageContains: []string{"descheduler"}},
		},
	},
	"keda": {
		CRDGroup: []string{"keda.sh"},
		Workloads: []workloadPattern{
			{NameContains: []string{"keda-operator"}},
		},
	},
	"ca": {
		Workloads: []workloadPattern{
			{NameContains: []string{"cluster-autoscaler"}},
			{ImageContains: []string{"cluster-autoscaler"}},
		},
	},

	// L3 训练编排
	"trainer": {
		CRDNames: []string{"trainjobs.trainer.kubeflow.org"},
		Workloads: []workloadPattern{
			{NameContains: []string{"trainer-controller-manager", "kubeflow-trainer"}},
		},
	},
	"jobset": {
		CRDNames: []string{"jobsets.jobset.x-k8s.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"jobset-controller-manager", "jobset"}},
		},
	},
	"mpi-operator": {
		CRDNames: []string{"mpijobs.kubeflow.org"},
		Workloads: []workloadPattern{
			{NameContains: []string{"mpi-operator"}},
		},
	},
	"kuberay": {
		CRDNames: []string{"rayjobs.ray.io", "rayclusters.ray.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"kuberay-operator"}},
		},
	},
	"katib": {
		CRDNames: []string{"experiments.kubeflow.org"},
		Workloads: []workloadPattern{
			{NameContains: []string{"katib-controller"}},
		},
	},
	"kfp": {
		CRDGroup: []string{"pipelines.kubeflow.org"},
		Workloads: []workloadPattern{
			{NameContains: []string{"ml-pipeline"}},
		},
	},
	"argo": {
		CRDNames: []string{"workflows.argoproj.io", "cronworkflows.argoproj.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"workflow-controller"}},
		},
	},
	"flyte": {
		CRDGroup: []string{"flyte.lyft.com", "flyte.org"},
		Workloads: []workloadPattern{
			{NameContains: []string{"flytepropeller", "flyteadmin", "flyteagent"}},
		},
	},

	// L4 推理服务
	"vllm": {
		Workloads: []workloadPattern{
			{NameContains: []string{"vllm"}},
			{ImageContains: []string{"vllm"}},
		},
	},
	"sglang": {
		Workloads: []workloadPattern{
			{NameContains: []string{"sglang"}},
			{ImageContains: []string{"sglang"}},
		},
	},
	"triton": {
		Workloads: []workloadPattern{
			{NameContains: []string{"tritonserver", "triton-inference-server"}},
			{ImageContains: []string{"tritonserver", "triton-inference-server"}},
		},
	},
	"tensorrtllm": {
		Workloads: []workloadPattern{
			{NameContains: []string{"tensorrt-llm", "trtllm"}},
			{ImageContains: []string{"tensorrt-llm", "trtllm"}},
		},
	},
	"kserve": {
		CRDNames: []string{"inferenceservices.serving.kserve.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"kserve-controller-manager"}},
		},
	},
	"gie": {
		CRDNames: []string{
			"inferencepools.inference.networking.x-k8s.io",
			"inferencepools.inference.networking.k8s.io",
		},
		Workloads: []workloadPattern{
			{NameContains: []string{"inference-extension", "inferencepool", "epp"}},
		},
	},
	"llmd": {
		Workloads: []workloadPattern{
			{NameContains: []string{"llm-d", "llmd"}},
			{ImageContains: []string{"llm-d", "llmd"}},
		},
	},
	"dynamo": {
		Workloads: []workloadPattern{
			{NameContains: []string{"dynamo"}},
			{ImageContains: []string{"dynamo"}},
		},
	},
	"aibrix": {
		Workloads: []workloadPattern{
			{NameContains: []string{"aibrix"}},
			{ImageContains: []string{"aibrix"}},
		},
	},
	"mooncake": {
		Workloads: []workloadPattern{
			{NameContains: []string{"mooncake"}},
			{ImageContains: []string{"mooncake"}},
		},
	},
	"knative": {
		CRDNames: []string{"services.serving.knative.dev"},
		Workloads: []workloadPattern{
			{NamespaceContains: "knative-serving", NameContains: []string{"activator", "controller", "autoscaler"}},
		},
	},
	"rayserve": {
		CRDNames: []string{"rayservices.ray.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"ray-serve", "rayserve"}},
		},
	},

	// L5 数据与存储
	"csi": {CSIDriver: true},
	"fluid": {
		CRDGroup: []string{"data.fluid.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"fluid-csi", "fluid-controller", "fluid"}},
		},
	},
	"juicefs": {
		Workloads: []workloadPattern{
			{NameContains: []string{"juicefs"}},
			{ImageContains: []string{"juicefs"}},
		},
	},
	"fs3": {
		Workloads: []workloadPattern{
			{NameContains: []string{"3fs", "hf3fs"}},
			{ImageContains: []string{"3fs", "hf3fs"}},
		},
	},
	"ceph": {
		CRDGroup: []string{"ceph.rook.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"ceph", "rook"}},
			{ImageContains: []string{"ceph"}},
		},
	},
	"minio": {
		Workloads: []workloadPattern{
			{NameContains: []string{"minio"}},
			{ImageContains: []string{"minio"}},
		},
	},
	"milvus": {
		CRDGroup: []string{"milvus.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"milvus"}},
			{ImageContains: []string{"milvus"}},
		},
	},

	// L6 高速网络
	"multus": {
		CRDNames: []string{"network-attachment-definitions.k8s.cni.cncf.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"multus"}},
			{ImageContains: []string{"multus"}},
		},
	},
	"sriov": {
		CRDGroup: []string{"sriovnetwork.openshift.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"sriov"}},
			{ImageContains: []string{"sriov"}},
		},
	},
	"rdma": {
		NodeResourcePrefix: []string{"rdma/"},
		Workloads: []workloadPattern{
			{NameContains: []string{"rdma-shared-device-plugin", "rdma"}},
			{ImageContains: []string{"rdma"}},
		},
		Soft: true,
	},
	"cilium": {
		CRDGroup: []string{"cilium.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"cilium"}},
			{ImageContains: []string{"cilium"}},
		},
	},
	"nixl": {
		Workloads: []workloadPattern{
			{NameContains: []string{"nixl"}},
			{ImageContains: []string{"nixl"}},
		},
		Soft: true,
	},

	// L7 平台与观测 + GitOps
	"kubeflow": {
		CRDGroup: []string{"kubeflow.org"},
		Workloads: []workloadPattern{
			{NamespaceEquals: "kubeflow"},
		},
	},
	"mlflow": {
		Workloads: []workloadPattern{
			{NameContains: []string{"mlflow"}},
			{ImageContains: []string{"mlflow"}},
		},
	},
	"feast": {
		Workloads: []workloadPattern{
			{NameContains: []string{"feast"}},
			{ImageContains: []string{"feast"}},
		},
	},
	"dcgm": {
		Workloads: []workloadPattern{
			{NameContains: []string{"dcgm"}},
			{ImageContains: []string{"dcgm-exporter", "dcgm"}},
		},
	},
	"prometheus": {
		CRDGroup:       []string{"monitoring.coreos.com"},
		Workloads:      []workloadPattern{{NameContains: []string{"prometheus"}}},
		PromConfigured: true,
	},
	"otel": {
		CRDGroup: []string{"opentelemetry.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"otel", "opentelemetry"}},
			{ImageContains: []string{"otelcol", "opentelemetry-collector"}},
		},
	},
	"grafana": {
		Workloads: []workloadPattern{
			{NameContains: []string{"grafana"}},
			{ImageContains: []string{"grafana"}},
		},
	},
	"karmada": {
		CRDGroup: []string{"cluster.karmada.io", "policy.karmada.io", "work.karmada.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"karmada"}},
		},
	},
	"kaito": {
		CRDGroup: []string{"kaito.sh"},
		Workloads: []workloadPattern{
			{NameContains: []string{"kaito"}},
			{ImageContains: []string{"kaito"}},
		},
	},
	"argocd": {
		CRDNames: []string{"applications.argoproj.io", "appprojects.argoproj.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"argocd-server", "argocd-application-controller", "argocd-repo-server"}},
		},
	},
	"flux": {
		CRDGroupContains: ".fluxcd.io",
		Workloads: []workloadPattern{
			{NameContains: []string{"source-controller", "kustomize-controller", "helm-controller"}},
		},
	},
	"rollouts": {
		CRDNames: []string{"rollouts.argoproj.io", "analysisruns.argoproj.io", "experiments.argoproj.io"},
		Workloads: []workloadPattern{
			{NameContains: []string{"argo-rollouts"}},
		},
	},
}

// scanInventory reads cluster facts once for the whole catalog. It deliberately
// avoids listing every Pod: workloads and node labels/resources are enough to
// identify the stack and stay cheap on large clusters.
func scanInventory(ctx context.Context, cs *cluster.ClientSet) inventory {
	inv := inventory{
		crds:           map[string]bool{},
		crdGroups:      map[string]bool{},
		nodeResources:  map[string]int{},
		nodeLabels:     map[string]int{},
		promConfigured: cs.PromClient != nil || cs.DiscoveredPrometheusURL != "",
	}

	var crdList apiextensionsv1.CustomResourceDefinitionList
	if err := cs.K8sClient.List(ctx, &crdList); err != nil {
		inv.partial = true
		inv.notes = append(inv.notes, "读取 CRD 失败，组件识别可能不完整："+err.Error())
	} else {
		for i := range crdList.Items {
			crd := &crdList.Items[i]
			inv.crds[strings.ToLower(crd.Name)] = true
			if crd.Spec.Group != "" {
				inv.crdGroups[strings.ToLower(crd.Spec.Group)] = true
			}
		}
	}

	var deployList appsv1.DeploymentList
	if err := cs.K8sClient.List(ctx, &deployList); err != nil {
		inv.partial = true
		inv.notes = append(inv.notes, "读取 Deployment 失败，组件识别可能不完整："+err.Error())
	} else {
		for i := range deployList.Items {
			inv.addDeployment(&deployList.Items[i])
		}
	}

	var dsList appsv1.DaemonSetList
	if err := cs.K8sClient.List(ctx, &dsList); err != nil {
		inv.partial = true
		inv.notes = append(inv.notes, "读取 DaemonSet 失败，组件识别可能不完整："+err.Error())
	} else {
		for i := range dsList.Items {
			ds := &dsList.Items[i]
			inv.workloads = append(inv.workloads, workloadInfo{
				Kind:      "DaemonSet",
				Namespace: ds.Namespace,
				Name:      ds.Name,
				Images:    workloadImages(ds.Spec.Template.Spec),
				Ready:     ds.Status.NumberReady,
				Desired:   ds.Status.DesiredNumberScheduled,
			})
		}
	}

	var stsList appsv1.StatefulSetList
	if err := cs.K8sClient.List(ctx, &stsList); err != nil {
		inv.partial = true
		inv.notes = append(inv.notes, "读取 StatefulSet 失败，组件识别可能不完整："+err.Error())
	} else {
		for i := range stsList.Items {
			sts := &stsList.Items[i]
			desired := int32(1)
			if sts.Spec.Replicas != nil {
				desired = *sts.Spec.Replicas
			}
			inv.workloads = append(inv.workloads, workloadInfo{
				Kind:      "StatefulSet",
				Namespace: sts.Namespace,
				Name:      sts.Name,
				Images:    workloadImages(sts.Spec.Template.Spec),
				Ready:     sts.Status.ReadyReplicas,
				Desired:   desired,
			})
		}
	}

	var nodeList corev1.NodeList
	if err := cs.K8sClient.List(ctx, &nodeList); err != nil {
		inv.partial = true
		inv.notes = append(inv.notes, "读取 Node 失败，组件识别可能不完整："+err.Error())
	} else {
		inv.nodeCount = len(nodeList.Items)
		for i := range nodeList.Items {
			node := &nodeList.Items[i]
			hasGPU := false
			for key := range node.Status.Allocatable {
				k := strings.ToLower(string(key))
				inv.nodeResources[k]++
				if k == "nvidia.com/gpu" || k == "amd.com/gpu" || strings.HasPrefix(k, "huawei.com/ascend") {
					hasGPU = true
				}
			}
			if hasGPU {
				inv.gpuNodes++
			}
			for key := range node.Labels {
				inv.nodeLabels[strings.ToLower(key)]++
			}
		}
	}

	var csiList storagev1.CSIDriverList
	if err := cs.K8sClient.List(ctx, &csiList); err != nil {
		// CSI is optional to infer; keep the rest of the scan usable.
		inv.notes = append(inv.notes, "读取 CSIDriver 失败："+err.Error())
	} else {
		for i := range csiList.Items {
			inv.csiDrivers = append(inv.csiDrivers, csiList.Items[i].Name)
		}
	}

	return inv
}

func (inv *inventory) addDeployment(d *appsv1.Deployment) {
	desired := int32(1)
	if d.Spec.Replicas != nil {
		desired = *d.Spec.Replicas
	}
	inv.workloads = append(inv.workloads, workloadInfo{
		Kind:      "Deployment",
		Namespace: d.Namespace,
		Name:      d.Name,
		Images:    workloadImages(d.Spec.Template.Spec),
		Ready:     d.Status.ReadyReplicas,
		Desired:   desired,
	})
}

func workloadImages(spec corev1.PodSpec) []string {
	images := make([]string, 0, len(spec.Containers)+len(spec.InitContainers))
	for _, c := range spec.InitContainers {
		if c.Image != "" {
			images = append(images, strings.ToLower(c.Image))
		}
	}
	for _, c := range spec.Containers {
		if c.Image != "" {
			images = append(images, strings.ToLower(c.Image))
		}
	}
	return images
}

func anyContains(haystacks []string, needles []string) bool {
	for _, h := range haystacks {
		for _, n := range needles {
			if n != "" && strings.Contains(h, strings.ToLower(n)) {
				return true
			}
		}
	}
	return false
}

func matchWorkload(w workloadInfo, p workloadPattern) bool {
	if p.Kind != "" && !strings.EqualFold(w.Kind, p.Kind) {
		return false
	}
	ns := strings.ToLower(w.Namespace)
	name := strings.ToLower(w.Name)
	if p.NamespaceEquals != "" && ns != strings.ToLower(p.NamespaceEquals) {
		return false
	}
	if p.NamespaceContains != "" && !strings.Contains(ns, strings.ToLower(p.NamespaceContains)) {
		return false
	}
	if len(p.NameContains) > 0 && !anyContains([]string{name}, p.NameContains) {
		return false
	}
	if len(p.ImageContains) > 0 && !anyContains(w.Images, p.ImageContains) {
		return false
	}
	return true
}

func (inv *inventory) detect(id string) (status, health string, evidence []Evidence) {
	rule, ok := detectRules[id]
	if !ok {
		return "unknown", "unknown", nil
	}
	if rule.Always {
		return "detected", "unknown", []Evidence{{Kind: "builtin", Name: "Kubernetes control plane"}}
	}

	evidence = append(evidence, inv.crdEvidence(rule)...)
	evidence = append(evidence, inv.workloadEvidence(rule)...)
	evidence = append(evidence, inv.nodeEvidence(rule)...)
	evidence = append(evidence, inv.integrationEvidence(rule)...)

	if len(evidence) == 0 {
		if rule.Soft || inv.partial {
			return "unknown", "unknown", nil
		}
		return "not_found", "unknown", nil
	}
	return "detected", workloadHealth(evidence), evidence
}

func (inv *inventory) crdEvidence(rule detectRule) []Evidence {
	var evidence []Evidence
	for _, crd := range rule.CRDNames {
		if inv.crds[strings.ToLower(crd)] {
			evidence = append(evidence, Evidence{Kind: "CRD", Name: crd})
		}
	}
	for _, group := range rule.CRDGroup {
		if inv.crdGroups[strings.ToLower(group)] {
			evidence = append(evidence, Evidence{Kind: "CRDGroup", Name: group})
		}
	}
	if rule.CRDGroupContains != "" {
		for group := range inv.crdGroups {
			if strings.Contains(group, strings.ToLower(rule.CRDGroupContains)) {
				evidence = append(evidence, Evidence{Kind: "CRDGroup", Name: group})
			}
		}
	}
	if rule.CRDNameContains != "" {
		for crd := range inv.crds {
			if strings.Contains(crd, strings.ToLower(rule.CRDNameContains)) {
				evidence = append(evidence, Evidence{Kind: "CRD", Name: crd})
			}
		}
	}
	return evidence
}

func (inv *inventory) workloadEvidence(rule detectRule) []Evidence {
	var evidence []Evidence
	for _, w := range inv.workloads {
		for _, p := range rule.Workloads {
			if matchWorkload(w, p) {
				detail := ""
				if w.Desired > 0 {
					detail = fmt.Sprintf("%d/%d ready", w.Ready, w.Desired)
				}
				evidence = append(evidence, Evidence{
					Kind:      w.Kind,
					Namespace: w.Namespace,
					Name:      w.Name,
					Detail:    detail,
				})
				break
			}
		}
	}
	return evidence
}

func (inv *inventory) nodeEvidence(rule detectRule) []Evidence {
	var evidence []Evidence
	for _, resource := range rule.NodeResources {
		if inv.nodeResources[strings.ToLower(resource)] > 0 {
			evidence = append(evidence, Evidence{
				Kind:   "NodeResource",
				Name:   resource,
				Detail: fmt.Sprintf("%d 个节点可分配", inv.nodeResources[strings.ToLower(resource)]),
			})
		}
	}
	for _, prefix := range rule.NodeResourcePrefix {
		for key, count := range inv.nodeResources {
			if strings.HasPrefix(key, strings.ToLower(prefix)) && count > 0 {
				evidence = append(evidence, Evidence{
					Kind:   "NodeResource",
					Name:   key,
					Detail: fmt.Sprintf("%d 个节点可分配", count),
				})
			}
		}
	}
	for _, prefix := range rule.NodeLabelPrefix {
		for key, count := range inv.nodeLabels {
			if strings.HasPrefix(key, strings.ToLower(prefix)) && count > 0 {
				evidence = append(evidence, Evidence{
					Kind:   "NodeLabel",
					Name:   key,
					Detail: fmt.Sprintf("%d 个节点", count),
				})
			}
		}
	}
	return evidence
}

func (inv *inventory) integrationEvidence(rule detectRule) []Evidence {
	var evidence []Evidence
	if rule.CSIDriver {
		for i, name := range inv.csiDrivers {
			if i >= 5 {
				break
			}
			evidence = append(evidence, Evidence{Kind: "CSIDriver", Name: name})
		}
	}
	if rule.PromConfigured && inv.promConfigured {
		evidence = append(evidence, Evidence{Kind: "Integration", Name: "Prometheus 已配置", Detail: "KubeOsprey 已发现 Prometheus 数据源"})
	}
	return evidence
}

func workloadHealth(evidence []Evidence) string {
	health := "unknown"
	for _, e := range evidence {
		if e.Detail == "" {
			continue
		}
		// Details formatted as "ready/desired ready" from workload matches.
		var ready, desired int
		if _, err := fmt.Sscanf(e.Detail, "%d/%d ready", &ready, &desired); err == nil && desired > 0 {
			if ready >= desired {
				if health == "unknown" || health == "healthy" {
					health = "healthy"
				}
			} else {
				health = "degraded"
			}
		}
	}
	return health
}

// Scan builds the live stack report for one cluster.
func Scan(ctx context.Context, cs *cluster.ClientSet) StackReport {
	inv := scanInventory(ctx, cs)
	report := StackReport{
		CatalogVersion: catalog.Version,
		AtlasURL:       catalog.Source,
		Cluster:        cs.Name,
		ScannedAt:      time.Now(),
		Partial:        inv.partial,
		Notes:          append([]string(nil), inv.notes...),
		Layers:         make([]LayerStatus, 0, len(layerInfos)),
	}
	if report.AtlasURL == "" {
		report.AtlasURL = SourceURL
	}

	byLayer := map[string][]ComponentStatus{}
	sum := StackSummary{
		Total:        len(catalog.Components),
		GPUNodes:     inv.gpuNodes,
		Nodes:        inv.nodeCount,
		Workloads:    len(inv.workloads),
		CRDs:         len(inv.crds),
		GPUResources: inv.nodeResources["nvidia.com/gpu"] + inv.nodeResources["amd.com/gpu"],
	}
	for _, comp := range catalog.Components {
		status, health, evidence := inv.detect(comp.ID)
		cs := ComponentStatus{
			Component: comp,
			Status:    status,
			Health:    health,
			Evidence:  evidence,
		}
		if status == "unknown" {
			cs.DetectionHint = manualHints[comp.ID]
			if cs.DetectionHint == "" {
				cs.DetectionHint = "该组件缺少可靠的自动识别特征，请按 Atlas 专题或集群实际配置人工确认"
			}
		}
		if len(cs.Evidence) > 5 {
			cs.Evidence = cs.Evidence[:5]
		}
		byLayer[comp.Layer] = append(byLayer[comp.Layer], cs)

		if comp.Hot {
			sum.HotTotal++
			if status == "detected" {
				sum.HotDetected++
			}
		}
		switch status {
		case "detected":
			sum.Detected++
		case "not_found":
			sum.NotFound++
		default:
			sum.Unknown++
		}
	}

	// Keep layer and component display order stable.
	for _, layer := range layerInfos {
		components := byLayer[layer.ID]
		ls := LayerStatus{
			LayerInfo:  layer,
			Components: components,
			Total:      len(components),
		}
		for _, c := range components {
			if c.Status == "detected" {
				ls.Detected++
			}
			if c.Hot {
				ls.HotTotal++
				if c.Status == "detected" {
					ls.HotDetected++
				}
			}
		}
		if ls.Detected > 0 {
			sum.LayersCovered++
		}
		report.Layers = append(report.Layers, ls)
	}
	report.Summary = sum

	for _, ls := range report.Layers {
		missingHot := make([]string, 0)
		missingIDs := make([]string, 0)
		for _, c := range ls.Components {
			if c.Hot && c.Status != "detected" {
				missingHot = append(missingHot, c.Name)
				missingIDs = append(missingIDs, c.ID)
			}
		}
		if len(missingHot) == 0 {
			continue
		}
		sort.Strings(missingHot)
		report.Recommendations = append(report.Recommendations, Recommendation{
			Layer:        ls.ID,
			LayerName:    ls.Name,
			Title:        fmt.Sprintf("%s %s：%d 个重点组件尚未检测到", ls.ID, ls.Name, len(missingHot)),
			Detail:       "按 Atlas 专题评估是否需要落地：" + strings.Join(missingHot, "、"),
			Missing:      missingHot,
			ComponentIDs: missingIDs,
			TopicURL:     ls.TopicURL,
		})
	}

	return report
}
