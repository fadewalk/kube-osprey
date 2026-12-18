package changeplan

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

// Blast risk levels stored in BlastRadius.RiskLevel. They are finer-grained
// than the LOW/MEDIUM/HIGH danger columns: critical collapses to HIGH there.
const (
	RiskLow      = "low"
	RiskMedium   = "medium"
	RiskHigh     = "high"
	RiskCritical = "critical"
)

// impactProbeTimeout bounds every best-effort cluster read done while
// computing the blast radius; probe failures never block plan creation.
const impactProbeTimeout = 5 * time.Second

// gpuResourceNames are the extended resources counted as GPUs.
var gpuResourceNames = map[string]bool{
	"nvidia.com/gpu": true,
	"amd.com/gpu":    true,
}

// workloadKinds are the kinds whose deletion/removal disrupts running pods.
var workloadKinds = map[string]bool{
	"Pod": true, "Deployment": true, "StatefulSet": true, "DaemonSet": true,
	"ReplicaSet": true, "ReplicationController": true, "Job": true, "CronJob": true,
}

// coreKinds are cluster-critical resources whose mutation or deletion can
// break the cluster itself rather than a single workload.
var coreKinds = map[string]bool{
	"Namespace": true, "Node": true, "PersistentVolume": true, "StorageClass": true,
	"ClusterRole": true, "ClusterRoleBinding": true, "PriorityClass": true,
	"CustomResourceDefinition": true, "ValidatingWebhookConfiguration": true,
	"MutatingWebhookConfiguration": true, "APIService": true, "IngressClass": true,
	"CSIDriver": true, "VolumeAttachment": true,
}

// nodeTools are the recognized node-level operation tool names.
var nodeTools = map[string]bool{
	"cordon_node": true, "uncordon_node": true, "drain_node": true, "delete_node": true,
}

// BlastRadius is the aggregated impact analysis of a change plan, persisted as
// ChangePlan.BlastRadiusJSON and recomputed on every AppendStep.
type BlastRadius struct {
	Clusters           []string `json:"clusters,omitempty"`
	Namespaces         []string `json:"namespaces,omitempty"`
	Resources          []string `json:"resources,omitempty"`
	Nodes              []string `json:"nodes,omitempty"`
	AffectedGpuCount   int64    `json:"affectedGpuCount,omitempty"`
	AffectedWorkloads  int      `json:"affectedWorkloads,omitempty"`
	RiskLevel          string   `json:"riskLevel"`
	RiskReasons        []string `json:"riskReasons,omitempty"`
	HasDestructiveStep bool     `json:"hasDestructiveStep"`
}

// StepImpact is one step's structured impact, persisted as
// ChangePlanStep.AffectedJSON. The cluster reads backing Replicas/Pods/
// GpuRequests are best-effort and may be absent.
type StepImpact struct {
	Cluster     string   `json:"cluster,omitempty"`
	Namespace   string   `json:"namespace,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Name        string   `json:"name,omitempty"`
	Node        string   `json:"node,omitempty"`
	Resource    string   `json:"resource,omitempty"`
	RiskLevel   string   `json:"riskLevel,omitempty"`
	RiskReasons []string `json:"riskReasons,omitempty"`
	Replicas    int64    `json:"replicas,omitempty"`
	Pods        int      `json:"pods,omitempty"`
	GpuRequests int64    `json:"gpuRequests,omitempty"`
	Workloads   []string `json:"workloads,omitempty"`
	Destructive bool     `json:"destructive,omitempty"`
}

// computeStepImpact extracts the step's targets from its tool args, grades
// its risk and, when the cluster client is reachable, probes affected pods
// and GPUs best-effort. snapshot is the dry-run after (or before) object.
func (s *Service) computeStepImpact(ctx context.Context, cs *cluster.ClientSet, toolName string, args map[string]any, snapshot map[string]any) *StepImpact {
	impact := &StepImpact{}
	if cs != nil {
		impact.Cluster = cs.Name
	}
	if node := mapString(args, "nodeName"); node != "" {
		impact.Node = node
		impact.Resource = "Node/" + node
	}
	impact.Namespace = mapString(args, "namespace")
	kind, name := mapString(args, "kind"), mapString(args, "name")
	if toolName == "helm_upgrade_release" {
		kind, name = "HelmRelease", mapString(args, "release")
	}
	if kind != "" && name != "" {
		impact.Kind, impact.Name = kind, name
		impact.Resource = kind + "/" + name
	}
	if raw := mapString(args, "yaml"); raw != "" {
		obj := &unstructured.Unstructured{}
		if err := yaml.Unmarshal([]byte(raw), &obj.Object); err == nil && obj.GetKind() != "" && obj.GetName() != "" {
			impact.Kind, impact.Name = obj.GetKind(), obj.GetName()
			impact.Resource = obj.GetKind() + "/" + obj.GetName()
			if impact.Namespace == "" {
				impact.Namespace = obj.GetNamespace()
			}
		}
	}
	if impact.Name != "" && kindMatches(impact.Kind, workloadKinds) {
		impact.Workloads = []string{workloadRef(impact.Namespace, impact.Kind, impact.Name)}
	}
	impact.Destructive = toolName == "delete_resource" ||
		toolName == "drain_node" || toolName == "delete_node"

	s.enrichImpact(ctx, cs, toolName, snapshot, impact)
	impact.RiskLevel, impact.RiskReasons = stepRisk(toolName, impact)
	return impact
}

// enrichImpact runs best-effort read-only probes to quantify the impact
// (affected replicas, pods and GPU requests). Any failure is swallowed.
func (s *Service) enrichImpact(ctx context.Context, cs *cluster.ClientSet, toolName string, snapshot map[string]any, impact *StepImpact) {
	if cs == nil || cs.K8sClient == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, impactProbeTimeout)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			klog.V(2).Infof("Blast radius probe recovered: %v", r)
		}
	}()

	switch {
	case impact.Node != "":
		probePodsOnNode(ctx, cs, impact.Node, impact)
	case toolName == "delete_resource" && strings.EqualFold(impact.Kind, "Pod"):
		impact.GpuRequests = gpuFromPodSnapshot(snapshot)
	case impact.Name != "" && kindMatches(impact.Kind, workloadKinds):
		probeWorkloadPods(ctx, cs, impact, snapshot)
	}
}

// probeWorkloadPods reads the workload's replica count and lists the pods its
// selector matches to sum their GPU requests.
func probeWorkloadPods(ctx context.Context, cs *cluster.ClientSet, impact *StepImpact, snapshot map[string]any) {
	if snapshot != nil {
		obj := &unstructured.Unstructured{Object: snapshot}
		if replicas, ok, _ := unstructured.NestedInt64(obj.Object, "spec", "replicas"); ok {
			impact.Replicas = replicas
		}
	}
	selector := selectorFromSnapshot(snapshot)
	if len(selector) == 0 {
		return
	}
	pods := &corev1.PodList{}
	if err := cs.K8sClient.List(ctx, pods, client.InNamespace(impact.Namespace), client.MatchingLabels(selector)); err != nil {
		klog.V(2).Infof("Blast radius pod probe failed for %s: %v", impact.Resource, err)
		return
	}
	for i := range pods.Items {
		if isLivePod(&pods.Items[i]) {
			impact.Pods++
			impact.GpuRequests += gpuFromPodSpec(&pods.Items[i].Spec)
		}
	}
}

// probePodsOnNode counts the pods scheduled on a node and their GPU requests.
func probePodsOnNode(ctx context.Context, cs *cluster.ClientSet, nodeName string, impact *StepImpact) {
	pods := &corev1.PodList{}
	// Field selectors need an informer index; read directly from the API
	// server and filter client-side so this works on every client setup.
	if err := cs.K8sClient.DirectReader().List(ctx, pods); err != nil {
		klog.V(2).Infof("Blast radius node probe failed for %s: %v", nodeName, err)
		return
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Spec.NodeName == nodeName && isLivePod(pod) {
			impact.Pods++
			impact.GpuRequests += gpuFromPodSpec(&pod.Spec)
		}
	}
}

// stepRisk grades one step and explains why, so approvers see the reason
// next to every high-risk entry in the plan.
func stepRisk(toolName string, impact *StepImpact) (string, []string) {
	target := describeTarget(impact)
	switch {
	case nodeTools[toolName]:
		reason := fmt.Sprintf("%s performs a node-level operation on node %s, disrupting every workload scheduled there", toolName, impact.Node)
		if impact.GpuRequests > 0 {
			reason += fmt.Sprintf(" (%d GPU request(s))", impact.GpuRequests)
		}
		return RiskCritical, []string{reason}
	case toolName == "delete_resource" && kindMatches(impact.Kind, coreKinds):
		return RiskCritical, []string{fmt.Sprintf("deletes cluster-critical resource %s", target)}
	case toolName == "delete_resource" && kindMatches(impact.Kind, workloadKinds):
		reason := fmt.Sprintf("deletes workload %s", target)
		if impact.Replicas > 0 {
			reason += fmt.Sprintf(" with %d replica(s)", impact.Replicas)
		}
		if impact.GpuRequests > 0 {
			reason += fmt.Sprintf(" requesting %d GPU(s)", impact.GpuRequests)
		}
		return RiskHigh, []string{reason}
	case toolName == "delete_resource":
		return RiskHigh, []string{fmt.Sprintf("deletes %s", target)}
	case toolName != "create_resource" && kindMatches(impact.Kind, coreKinds):
		return RiskHigh, []string{fmt.Sprintf("%s modifies cluster-critical resource %s", toolName, target)}
	case toolName == "helm_upgrade_release":
		reason := fmt.Sprintf("upgrades helm release %s", target)
		if impact.GpuRequests > 0 {
			return RiskHigh, []string{reason + fmt.Sprintf(", affecting %d GPU request(s)", impact.GpuRequests)}
		}
		return RiskMedium, []string{reason}
	case toolName == "create_resource":
		return RiskLow, nil
	default:
		return RiskMedium, nil
	}
}

// aggregateBlastRadius merges per-step impacts into the plan-level analysis.
// A destructive step spanning multiple namespaces bumps the risk one level.
func aggregateBlastRadius(impacts []*StepImpact) *BlastRadius {
	br := &BlastRadius{RiskLevel: RiskLow}
	workloads := map[string]bool{}
	for _, impact := range impacts {
		if impact == nil {
			continue
		}
		br.Clusters = addUnique(br.Clusters, impact.Cluster)
		if impact.Namespace != "" {
			br.Namespaces = addUnique(br.Namespaces, impact.Namespace)
		}
		if impact.Resource != "" {
			br.Resources = addUnique(br.Resources, impact.Resource)
		}
		if impact.Node != "" {
			br.Nodes = addUnique(br.Nodes, impact.Node)
		}
		for _, w := range impact.Workloads {
			workloads[w] = true
		}
		br.AffectedGpuCount += impact.GpuRequests
		br.HasDestructiveStep = br.HasDestructiveStep || impact.Destructive
		br.RiskLevel = maxRiskLevel(br.RiskLevel, impact.RiskLevel)
		br.RiskReasons = append(br.RiskReasons, impact.RiskReasons...)
	}
	br.AffectedWorkloads = len(workloads)
	if br.HasDestructiveStep && len(br.Namespaces) >= 2 {
		br.RiskLevel = bumpRiskLevel(br.RiskLevel)
		br.RiskReasons = append(br.RiskReasons,
			fmt.Sprintf("destructive change spans %d namespaces", len(br.Namespaces)))
	}
	sort.Strings(br.Clusters)
	sort.Strings(br.Namespaces)
	sort.Strings(br.Resources)
	sort.Strings(br.Nodes)
	sort.Strings(br.RiskReasons)
	return br
}

// recomputeBlastRadius rebuilds the plan's blast radius from its persisted
// step impacts and raises DangerLevel to match, never lowering it.
func recomputeBlastRadius(tx *gormDB, planID uint) (*BlastRadius, error) {
	var steps []model.ChangePlanStep
	if err := tx.Where("plan_id = ?", planID).Order("seq ASC").Find(&steps).Error; err != nil {
		return nil, err
	}
	impacts := make([]*StepImpact, 0, len(steps))
	for i := range steps {
		if steps[i].AffectedJSON == "" {
			continue
		}
		impact := &StepImpact{}
		if err := json.Unmarshal([]byte(steps[i].AffectedJSON), impact); err != nil {
			continue
		}
		impacts = append(impacts, impact)
	}
	br := aggregateBlastRadius(impacts)
	raw, err := json.Marshal(br)
	if err != nil {
		return nil, err
	}
	if err := tx.Model(&model.ChangePlan{}).Where("id = ?", planID).Updates(map[string]any{
		"blast_radius_json": string(raw),
		"danger_level":      model.MaxDangerLevel(storedDanger(tx, planID), dangerForRisk(br.RiskLevel)),
	}).Error; err != nil {
		return nil, err
	}
	return br, nil
}

// storedDanger reads the plan's current danger level so recompute only
// ever raises it.
func storedDanger(tx *gormDB, planID uint) string {
	var plan model.ChangePlan
	if err := tx.Select("danger_level").First(&plan, planID).Error; err != nil {
		return model.DangerLevelLow
	}
	return plan.DangerLevel
}

func dangerForRisk(level string) string {
	switch level {
	case RiskCritical, RiskHigh:
		return model.DangerLevelHigh
	case RiskMedium:
		return model.DangerLevelMedium
	default:
		return model.DangerLevelLow
	}
}

func describeTarget(impact *StepImpact) string {
	target := impact.Resource
	if target == "" {
		target = "unknown target"
	}
	if impact.Namespace != "" {
		return fmt.Sprintf("%s in namespace %s", target, impact.Namespace)
	}
	return target
}

func workloadRef(ns, kind, name string) string {
	if ns == "" {
		return kind + "/" + name
	}
	return ns + "/" + kind + "/" + name
}

// kindMatches matches a kind against a set, tolerating lowercase tool-arg
// spellings like "deployment" or "nodes".
func kindMatches(kind string, set map[string]bool) bool {
	if set[kind] {
		return true
	}
	for k := range set {
		if strings.EqualFold(k, kind) {
			return true
		}
	}
	return false
}

func selectorFromSnapshot(snapshot map[string]any) map[string]string {
	if snapshot == nil {
		return nil
	}
	obj := &unstructured.Unstructured{Object: snapshot}
	raw, ok, _ := unstructured.NestedMap(obj.Object, "spec", "selector", "matchLabels")
	if !ok {
		// Services and some CRDs keep labels directly under spec.selector.
		raw, ok, _ = unstructured.NestedMap(obj.Object, "spec", "selector")
	}
	if !ok || raw == nil {
		return nil
	}
	selector := make(map[string]string, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			selector[k] = s
		}
	}
	return selector
}

func gpuFromPodSnapshot(snapshot map[string]any) int64 {
	if snapshot == nil {
		return 0
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return 0
	}
	pod := &corev1.Pod{}
	if err := json.Unmarshal(raw, pod); err != nil {
		return 0
	}
	return gpuFromPodSpec(&pod.Spec)
}

func gpuFromPodSpec(spec *corev1.PodSpec) int64 {
	var total int64
	for i := range spec.Containers {
		total += gpuFromContainer(&spec.Containers[i])
	}
	for i := range spec.InitContainers {
		total += gpuFromContainer(&spec.InitContainers[i])
	}
	return total
}

func gpuFromContainer(c *corev1.Container) int64 {
	var total int64
	for name, qty := range c.Resources.Requests {
		if gpuResourceNames[string(name)] {
			total += qty.Value()
		}
	}
	return total
}

func isLivePod(pod *corev1.Pod) bool {
	return pod.DeletionTimestamp == nil &&
		pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed
}

func addUnique(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, item := range list {
		if item == v {
			return list
		}
	}
	return append(list, v)
}

var riskRank = map[string]int{RiskLow: 0, RiskMedium: 1, RiskHigh: 2, RiskCritical: 3}

func maxRiskLevel(a, b string) string {
	if riskRank[b] > riskRank[a] {
		return b
	}
	return a
}

func bumpRiskLevel(level string) string {
	switch level {
	case RiskLow:
		return RiskMedium
	case RiskMedium:
		return RiskHigh
	default:
		return RiskCritical
	}
}
