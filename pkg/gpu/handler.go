package gpu

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
)

// standardConditions are the node conditions every cluster has; anything else
// was published by an extension agent such as NVSentinel or node-problem-detector.
var standardConditions = map[corev1.NodeConditionType]bool{
	corev1.NodeReady:              true,
	corev1.NodeMemoryPressure:     true,
	corev1.NodeDiskPressure:       true,
	corev1.NodePIDPressure:        true,
	corev1.NodeNetworkUnavailable: true,
}

type Handler struct{}

func NewHandler() *Handler {
	return &Handler{}
}

// ListNodes returns every GPU-capable node with its cards and health.
func (h *Handler) ListNodes(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	nodes, err := collectNodes(c.Request.Context(), cs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"nodes": nodes})
}

// GetOverview rolls the fleet up into the numbers a landing page needs.
func (h *Handler) GetOverview(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	nodes, err := collectNodes(ctx, cs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	overview := Overview{Nodes: len(nodes)}
	for i := range nodes {
		n := nodes[i]
		overview.Capacity += n.Allocatable
		overview.Allocated += n.Allocated
		overview.Free += n.Free
		if n.Quarantined || !n.Ready {
			overview.QuarantinedNodes++
		} else {
			overview.HealthyNodes++
		}
	}
	queued, err := collectQueue(ctx, cs, nil)
	if err == nil {
		overview.PendingGPUJobs = len(queued)
	}
	c.JSON(http.StatusOK, overview)
}

// ListQueue explains why GPU workloads are not scheduled yet.
func (h *Handler) ListQueue(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	pods, err := collectQueue(c.Request.Context(), cs, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"pods": pods})
}

func clusterFrom(c *gin.Context) (*cluster.ClientSet, bool) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	user := c.MustGet("user").(model.User)
	if !rbac.CanAccessCluster(user, cs.Name) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return nil, false
	}
	return cs, true
}

func collectNodes(ctx context.Context, cs *cluster.ClientSet) ([]NodeGPU, error) {
	var nodeList corev1.NodeList
	if err := cs.K8sClient.List(ctx, &nodeList); err != nil {
		return nil, err
	}

	// Only walk pods when at least one node actually has accelerators.
	hasGPU := false
	for i := range nodeList.Items {
		if _, _, ok := nodeGPUResource(&nodeList.Items[i]); ok {
			hasGPU = true
			break
		}
	}
	if !hasGPU {
		return []NodeGPU{}, nil
	}

	pods, err := listPods(ctx, cs)
	if err != nil {
		return nil, err
	}

	// Bucket pods by node once. Attribution then only ever scans the pods that
	// share a node with the accelerator, instead of rescanning the whole
	// cluster for every GPU node.
	gpuNodes := make(map[string]bool, len(nodeList.Items))
	for i := range nodeList.Items {
		if _, _, ok := nodeGPUResource(&nodeList.Items[i]); ok {
			gpuNodes[nodeList.Items[i].Name] = true
		}
	}
	podsByNode := make(map[string][]corev1.Pod, len(gpuNodes))
	for i := range pods {
		name := pods[i].Spec.NodeName
		if name == "" || !gpuNodes[name] {
			continue
		}
		podsByNode[name] = append(podsByNode[name], pods[i])
	}

	workloads := resolveWorkloads(ctx, cs, pods)

	result := make([]NodeGPU, 0, len(nodeList.Items))
	for i := range nodeList.Items {
		node := &nodeList.Items[i]
		vendor, key, ok := nodeGPUResource(node)
		if !ok {
			continue
		}
		result = append(result, buildNodeGPU(node, vendor, key, podsByNode[node.Name], workloads))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

// nodeGPUResource finds the accelerator resource name a node advertises.
func nodeGPUResource(node *corev1.Node) (vendor string, key corev1.ResourceName, ok bool) {
	for resName, v := range resourceKeys {
		name := corev1.ResourceName(resName)
		if _, exists := node.Status.Allocatable[name]; exists {
			return v, name, true
		}
	}
	return "", "", false
}

func buildNodeGPU(node *corev1.Node, vendor string, key corev1.ResourceName, pods []corev1.Pod, workloads map[string]*WorkloadRef) NodeGPU {
	allocQuantity := node.Status.Allocatable[key]
	capacityQuantity := node.Status.Capacity[key]
	allocatable := int(allocQuantity.Value())
	capacity := int(capacityQuantity.Value())

	out := NodeGPU{
		Name:          node.Name,
		Schedulable:   !node.Spec.Unschedulable,
		Vendor:        vendor,
		Model:         firstLabel(node, "nvidia.com/gpu.product", "gpu.intel.com/product", "amd.com/gpu.product"),
		DriverVersion: driverVersion(node),
		CUDAVersion:   node.Labels["nvidia.com/cuda.runtime.version"],
		MIGEnabled:    node.Labels["nvidia.com/mig.config"] != "" && node.Labels["nvidia.com/mig.config"] != "all-disabled",
		Capacity:      capacity,
		Allocatable:   allocatable,
	}

	for _, cond := range node.Status.Conditions {
		if cond.Type == corev1.NodeReady {
			out.Ready = cond.Status == corev1.ConditionTrue
			continue
		}
		if standardConditions[cond.Type] {
			continue
		}
		transition := ""
		if !cond.LastTransitionTime.IsZero() {
			transition = cond.LastTransitionTime.UTC().Format(time.RFC3339)
		}
		out.Health = append(out.Health, HealthCondition{
			Type:               string(cond.Type),
			Status:             string(cond.Status),
			Reason:             cond.Reason,
			Message:            cond.Message,
			LastTransitionTime: transition,
			Problem:            conditionIsProblem(string(cond.Type), string(cond.Status)),
		})
	}

	for _, taint := range node.Spec.Taints {
		out.Taints = append(out.Taints, NodeTaint{Key: taint.Key, Value: taint.Value, Effect: string(taint.Effect)})
	}
	if node.Spec.Unschedulable {
		out.Quarantined = true
	}
	for _, taint := range node.Spec.Taints {
		if taint.Effect == corev1.TaintEffectNoSchedule || taint.Effect == corev1.TaintEffectNoExecute {
			out.Quarantined = true
		}
	}

	out.Cards = buildCards(node.Name, key, allocatable, out.Model, pods, workloads)
	for _, card := range out.Cards {
		if card.Owner != nil {
			out.Allocated++
		}
	}
	out.Free = out.Allocatable - out.Allocated
	if out.Free < 0 {
		out.Free = 0
	}
	return out
}

// buildCards resolves card ownership in two passes: exact UUID matches from the
// device plugin first, then a positional fill for pods that only declare a count.
func buildCards(nodeName string, key corev1.ResourceName, total int, model string, pods []corev1.Pod, workloads map[string]*WorkloadRef) []Card {
	if total <= 0 {
		return nil
	}
	cards := make([]Card, 0, total)
	for i := 0; i < total; i++ {
		cards = append(cards, Card{Index: i, Model: model, Vendor: vendorOf(key)})
	}

	claimed := make(map[int]bool)

	type pendingOwner struct {
		owner   CardOwner
		uuids   []string
		count   int
		hasUUID bool
	}
	var pending []pendingOwner

	for i := range pods {
		pod := &pods[i]
		if pod.Spec.NodeName != nodeName {
			continue
		}
		if pod.Status.Phase != corev1.PodRunning && pod.Status.Phase != corev1.PodPending {
			continue
		}
		for j := range pod.Spec.Containers {
			container := &pod.Spec.Containers[j]
			count := containerGPURequest(container, key)
			if count == 0 {
				continue
			}
			uuids := containerGPUUUIDs(container)
			pending = append(pending, pendingOwner{
				owner: CardOwner{
					Namespace: pod.Namespace,
					Pod:       pod.Name,
					Container: container.Name,
					Phase:     string(pod.Status.Phase),
					VGPU:      count != 1 && uuids != nil && len(uuids) == 1,
					Workload:  workloads[pod.Namespace+"/"+pod.Name],
				},
				uuids:   uuids,
				count:   count,
				hasUUID: len(uuids) > 0,
			})
		}
	}

	// Pass 1: pin by UUID.
	for i := range pending {
		if !pending[i].hasUUID {
			continue
		}
		for _, uuid := range pending[i].uuids {
			index := uuidToIndex(uuid, total)
			if index < 0 || claimed[index] {
				continue
			}
			card := &cards[index]
			if card.UUID == "" {
				card.UUID = uuid
			}
			owner := pending[i].owner
			card.Owner = &owner
			card.Attribution = AttributionUUID
			claimed[index] = true
		}
		pending[i].uuids = nil
	}

	// Pass 2: fill the rest positionally and label it as inferred.
	for i := range pending {
		if pending[i].hasUUID {
			continue
		}
		remaining := pending[i].count
		for index := 0; index < total && remaining > 0; index++ {
			if claimed[index] {
				continue
			}
			owner := pending[i].owner
			cards[index].Owner = &owner
			cards[index].Attribution = AttributionInferred
			claimed[index] = true
			remaining--
		}
	}

	return cards
}

func vendorOf(key corev1.ResourceName) string {
	if v, ok := resourceKeys[string(key)]; ok {
		return v
	}
	return ""
}

func containerGPURequest(container *corev1.Container, key corev1.ResourceName) int {
	// Extended resources are only valid in limits; requests are defaulted from
	// them by the API server, so reading limits is enough.
	if quantity, ok := container.Resources.Limits[key]; ok {
		return int(quantity.Value())
	}
	return 0
}

// containerGPUUUIDs reads the device plugin assigned UUIDs. NVIDIA writes them
// to NVIDIA_VISIBLE_DEVICES, AMD to AMD_VISIBLE_DEVICES. Numeric index lists
// (CUDA_VISIBLE_DEVICES) are deliberately ignored: they are relative to the
// container, not the node, and would produce wrong ownership.
func containerGPUUUIDs(container *corev1.Container) []string {
	for _, env := range container.Env {
		var value string
		switch env.Name {
		case "NVIDIA_VISIBLE_DEVICES", "AMD_VISIBLE_DEVICES":
			value = env.Value
		default:
			continue
		}
		if value == "" || value == "all" || value == "none" || value == "void" {
			continue
		}
		parts := strings.Split(value, ",")
		uuids := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "GPU-") {
				uuids = append(uuids, part)
			}
		}
		if len(uuids) > 0 {
			return uuids
		}
	}
	return nil
}

// uuidToIndex maps a GPU UUID to a card slot. Nothing in the Kubernetes API
// tells us the node-local ordering, so a stable hash is the honest option: the
// same UUID always lands on the same slot for a given card count.
func uuidToIndex(uuid string, total int) int {
	if total <= 0 {
		return -1
	}
	hash := 0
	for _, r := range uuid {
		hash = (hash*31 + int(r)) % 1_000_003
	}
	return hash % total
}

func firstLabel(node *corev1.Node, keys ...string) string {
	for _, key := range keys {
		if value := node.Labels[key]; value != "" {
			return value
		}
	}
	return ""
}

func driverVersion(node *corev1.Node) string {
	if value := node.Labels["nvidia.com/gpu.driver-version"]; value != "" {
		return value
	}
	major := node.Labels["nvidia.com/cuda.driver.major"]
	minor := node.Labels["nvidia.com/cuda.driver.minor"]
	if major == "" {
		return ""
	}
	if minor == "" {
		return major
	}
	return major + "." + minor
}

// listPods reads every pod in the cluster. The project's Kubernetes client is
// backed by a shared informer cache, which rejects the continue list option,
// so paging is not available here; the cache read itself is local and cheap.
func listPods(ctx context.Context, cs *cluster.ClientSet) ([]corev1.Pod, error) {
	var pods corev1.PodList
	if err := cs.K8sClient.List(ctx, &pods); err != nil {
		return nil, err
	}
	return pods.Items, nil
}

// positiveConditionMarkers are the words agents use when a condition reports
// good news, so a True status means healthy. Everything else — Xid errors,
// thermal warnings, health failures — reads the opposite way: True is bad.
var positiveConditionMarkers = []string{"ready", "healthy", "loaded", "available", "ok", "good"}

func conditionIsProblem(conditionType, status string) bool {
	name := strings.ToLower(conditionType)
	positive := false
	for _, marker := range positiveConditionMarkers {
		if strings.Contains(name, marker) {
			positive = true
			break
		}
	}
	if positive {
		return status != string(corev1.ConditionTrue)
	}
	return status == string(corev1.ConditionTrue)
}

func collectQueue(ctx context.Context, cs *cluster.ClientSet, pods []corev1.Pod) ([]QueuedPod, error) {
	if pods == nil {
		var err error
		pods, err = listPods(ctx, cs)
		if err != nil {
			return nil, err
		}
	}

	var pendingPods []corev1.Pod
	var queued []QueuedPod
	for i := range pods {
		pod := &pods[i]
		if pod.Status.Phase != corev1.PodPending {
			continue
		}
		gpuCount := 0
		for j := range pod.Spec.Containers {
			for resName := range resourceKeys {
				if quantity, ok := pod.Spec.Containers[j].Resources.Limits[corev1.ResourceName(resName)]; ok {
					gpuCount += int(quantity.Value())
				}
			}
		}
		if gpuCount == 0 {
			continue
		}

		entry := QueuedPod{
			Namespace: pod.Namespace,
			Pod:       pod.Name,
			GPU:       gpuCount,
		}
		if owner := metav1Owner(pod); owner != "" {
			parts := strings.SplitN(owner, "/", 2)
			entry.OwnerKind = parts[0]
			if len(parts) > 1 {
				entry.OwnerName = parts[1]
			}
		}
		if !pod.CreationTimestamp.IsZero() {
			entry.Since = pod.CreationTimestamp.UTC().Format(time.RFC3339)
			entry.Age = ageOf(pod.CreationTimestamp.Time)
		}

		scheduled := true
		for _, cond := range pod.Status.Conditions {
			if cond.Type != corev1.PodScheduled {
				continue
			}
			if cond.Status == corev1.ConditionFalse {
				scheduled = false
				entry.Message = cond.Message
			}
		}
		if scheduled {
			continue
		}
		entry.Reason = classifyQueueReason(entry.Message)
		pendingPods = append(pendingPods, *pod)
		queued = append(queued, entry)
	}

	// Only the pending set needs attribution: those are the rows people act on.
	workloads := resolveWorkloads(ctx, cs, pendingPods)
	for i := range queued {
		key := queued[i].Namespace + "/" + queued[i].Pod
		queued[i].Workload = workloads[key]
	}

	sort.Slice(queued, func(i, j int) bool {
		if queued[i].Since == queued[j].Since {
			return queued[i].Pod < queued[j].Pod
		}
		return queued[i].Since < queued[j].Since
	})
	return queued, nil
}

func classifyQueueReason(message string) QueueReason {
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "insufficient") && (strings.Contains(lower, "gpu") || strings.Contains(lower, "nvidia") || strings.Contains(lower, "amd")):
		return ReasonInsufficientGPU
	case strings.Contains(lower, "untolerated taint") || strings.Contains(lower, "had taint") || strings.Contains(lower, "taint"):
		return ReasonTaintMismatch
	case strings.Contains(lower, "didn't match") || strings.Contains(lower, "node affinity") || strings.Contains(lower, "nodeselector") || strings.Contains(lower, "node selector"):
		return ReasonSelectorMismatch
	case strings.Contains(lower, "unschedulable") || strings.Contains(lower, "cordoned"):
		return ReasonUnschedulable
	default:
		return ReasonUnknown
	}
}

func metav1Owner(pod *corev1.Pod) string {
	for _, ref := range pod.OwnerReferences {
		return ref.Kind + "/" + ref.Name
	}
	return ""
}

func ageOf(created time.Time) string {
	duration := time.Since(created)
	if duration < time.Minute {
		return "just now"
	}
	days := int(duration.Hours()) / 24
	hours := int(duration.Hours()) % 24
	minutes := int(duration.Minutes()) % 60
	switch {
	case days > 0:
		return plural(days, "d") + plural(hours, "h")
	case hours > 0:
		return plural(hours, "h") + plural(minutes, "m")
	default:
		return plural(minutes, "m")
	}
}

func plural(value int, unit string) string {
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value) + unit
}
