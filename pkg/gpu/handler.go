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

// ListNodes returns every GPU-capable node with its cards, health and — when
// the cluster exposes DCGM metrics — live card telemetry. ?node=, ?pod= and
// ?namespace= narrow the view against the cached snapshot in memory.
func (h *Handler) ListNodes(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	nodes, err := BuildNodes(c.Request.Context(), cs, cs.Name,
		c.Query("node"), c.Query("namespace"), c.Query("pod"), wantsRefresh(c))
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
	overview, err := BuildOverview(c.Request.Context(), cs, cs.Name, wantsRefresh(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, overview)
}

// ListQueue explains why GPU workloads are not scheduled yet.
func (h *Handler) ListQueue(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	report, err := BuildQueue(c.Request.Context(), cs, cs.Name, wantsRefresh(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, report)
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

// anyGPUNode reports whether any node advertises an accelerator resource.
func anyGPUNode(nodes []corev1.Node) bool {
	for i := range nodes {
		if _, _, ok := nodeGPUResource(&nodes[i]); ok {
			return true
		}
	}
	return false
}

// buildNodeGPUs derives the per-node GPU view from one nodes/pods snapshot.
// Pods are bucketed by node in a single pass (the informer-backed client
// serves the whole list from local cache; the spec.nodeName field indexer in
// pkg/kube only helps single-node reads, which this page never does).
// Attribution then only ever scans the pods that share a node with the
// accelerator, instead of rescanning the whole cluster for every GPU node.
func buildNodeGPUs(allNodes []corev1.Node, pods []corev1.Pod, workloads map[string]*WorkloadRef) []NodeGPU {
	// Only walk pods when at least one node actually has accelerators.
	if !anyGPUNode(allNodes) {
		return []NodeGPU{}
	}

	gpuNodes := make(map[string]bool, len(allNodes))
	for i := range allNodes {
		if _, _, ok := nodeGPUResource(&allNodes[i]); ok {
			gpuNodes[allNodes[i].Name] = true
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

	result := make([]NodeGPU, 0, len(allNodes))
	for i := range allNodes {
		node := &allNodes[i]
		vendor, key, ok := nodeGPUResource(node)
		if !ok {
			continue
		}
		result = append(result, buildNodeGPU(node, vendor, key, podsByNode[node.Name], workloads))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

// nodeGPUResource finds the accelerator resource name a node advertises: a
// whole-GPU key when present, otherwise any MIG slice key. mig.strategy=single
// nodes advertise only nvidia.com/mig-* resources, so they must be recognised
// here instead of being skipped as CPU-only. On MIG-only nodes key is the
// first profile (sorted by resource name) and the real capacity comes from
// every MIG profile, not from key alone.
func nodeGPUResource(node *corev1.Node) (vendor string, key corev1.ResourceName, ok bool) {
	for resName, v := range resourceKeys {
		name := corev1.ResourceName(resName)
		if _, exists := node.Status.Allocatable[name]; exists {
			return v, name, true
		}
	}
	if names := migResourceNames(node.Status.Allocatable); len(names) > 0 {
		return VendorNVIDIA, names[0], true
	}
	if names := migResourceNames(node.Status.Capacity); len(names) > 0 {
		return VendorNVIDIA, names[0], true
	}
	return "", "", false
}

// migResourcePrefix marks NVIDIA MIG slice resources, e.g. nvidia.com/mig-1g.5gb.
const migResourcePrefix = "nvidia.com/mig-"

// isMIGResourceName reports whether an extended resource names a MIG slice.
func isMIGResourceName(name corev1.ResourceName) bool {
	return strings.HasPrefix(string(name), migResourcePrefix)
}

// migProfileOf strips the resource prefix: "nvidia.com/mig-1g.5gb" → "1g.5gb".
func migProfileOf(name corev1.ResourceName) string {
	return strings.TrimPrefix(string(name), migResourcePrefix)
}

// migResourceNames returns the node's MIG slice resource names in sorted order
// so derived views stay deterministic.
func migResourceNames(list corev1.ResourceList) []corev1.ResourceName {
	names := make([]corev1.ResourceName, 0, len(list))
	for name := range list {
		if isMIGResourceName(name) {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool { return names[i] < names[j] })
	return names
}

// acceleratorLimit sums a container's limits across every accelerator resource:
// the whole-GPU keys plus all nvidia.com/mig-* slices.
func acceleratorLimit(container *corev1.Container) int {
	total := 0
	for name, quantity := range container.Resources.Limits {
		if _, plain := resourceKeys[string(name)]; plain || isMIGResourceName(name) {
			total += int(quantity.Value())
		}
	}
	return total
}

func buildNodeGPU(node *corev1.Node, vendor string, key corev1.ResourceName, pods []corev1.Pod, workloads map[string]*WorkloadRef) NodeGPU {
	// A whole-GPU resource drives capacity; MIG-only nodes (mig.strategy=single)
	// aggregate their slices instead.
	_, plainGPU := resourceKeys[string(key)]

	out := NodeGPU{
		Name:          node.Name,
		Schedulable:   !node.Spec.Unschedulable,
		Vendor:        vendor,
		Model:         firstLabel(node, "nvidia.com/gpu.product", "gpu.intel.com/product", "amd.com/gpu.product"),
		DriverVersion: driverVersion(node),
		CUDAVersion:   node.Labels["nvidia.com/cuda.runtime.version"],
		MIGEnabled:    node.Labels["nvidia.com/mig.config"] != "" && node.Labels["nvidia.com/mig.config"] != "all-disabled",
	}

	plainAllocatable := 0
	if plainGPU {
		capacityQuantity := node.Status.Capacity[key]
		allocQuantity := node.Status.Allocatable[key]
		out.Capacity = int(capacityQuantity.Value())
		out.Allocatable = int(allocQuantity.Value())
		plainAllocatable = out.Allocatable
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

	// Every nvidia.com/mig-* resource the node advertises becomes a profile
	// summary plus one card per schedulable slice, so single-strategy nodes
	// are never skipped. Mixed-strategy nodes count whole GPUs and slices as
	// distinct devices: capacity and cards cover both pools.
	migProfiles := collectMIGProfiles(node, pods)
	out.MIGProfiles = migProfileSummaries(migProfiles)
	for i := range migProfiles {
		out.Capacity += migProfiles[i].capacity
		out.Allocatable += migProfiles[i].allocatable
	}

	if plainGPU {
		out.Cards = buildCards(node.Name, key, plainAllocatable, out.Model, pods, workloads)
	}
	out.Cards = append(out.Cards, buildMIGCards(node.Name, out.Model, migProfiles, pods, workloads, len(out.Cards))...)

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

// migProfileState is the internal per-profile MIG state shared between the
// JSON summary and card generation.
type migProfileState struct {
	key         corev1.ResourceName
	profile     string
	capacity    int
	allocatable int
	allocated   int
}

// collectMIGProfiles reads every nvidia.com/mig-* resource from the node's
// capacity and allocatable (union, sorted) and counts what pods on the node
// already requested per profile.
func collectMIGProfiles(node *corev1.Node, pods []corev1.Pod) []migProfileState {
	keySet := map[corev1.ResourceName]bool{}
	for _, name := range migResourceNames(node.Status.Capacity) {
		keySet[name] = true
	}
	for _, name := range migResourceNames(node.Status.Allocatable) {
		keySet[name] = true
	}
	if len(keySet) == 0 {
		return nil
	}
	keys := make([]corev1.ResourceName, 0, len(keySet))
	for name := range keySet {
		keys = append(keys, name)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	profiles := make([]migProfileState, 0, len(keys))
	for _, key := range keys {
		capacityQuantity := node.Status.Capacity[key]
		allocQuantity := node.Status.Allocatable[key]
		state := migProfileState{
			key:         key,
			profile:     migProfileOf(key),
			capacity:    int(capacityQuantity.Value()),
			allocatable: int(allocQuantity.Value()),
		}
		for i := range pods {
			pod := &pods[i]
			if pod.Spec.NodeName != node.Name {
				continue
			}
			if pod.Status.Phase != corev1.PodRunning && pod.Status.Phase != corev1.PodPending {
				continue
			}
			for j := range pod.Spec.Containers {
				if quantity, ok := pod.Spec.Containers[j].Resources.Limits[key]; ok {
					state.allocated += int(quantity.Value())
				}
			}
		}
		profiles = append(profiles, state)
	}
	return profiles
}

// migProfileSummaries converts the internal state into the JSON contract:
// capacity, allocated and the schedulable remainder per profile.
func migProfileSummaries(states []migProfileState) []MIGProfileSummary {
	if len(states) == 0 {
		return nil
	}
	out := make([]MIGProfileSummary, 0, len(states))
	for _, state := range states {
		available := state.allocatable - state.allocated
		if available < 0 {
			available = 0
		}
		out = append(out, MIGProfileSummary{
			Profile:   state.profile,
			Capacity:  state.capacity,
			Allocated: state.allocated,
			Available: available,
		})
	}
	return out
}

// buildMIGCards materialises one card per schedulable MIG slice, grouped by
// profile, and attributes slices positionally to pods that requested the same
// profile: the MIG device plugin assigns slices opaquely, so ownership stays
// inferred. startIndex keeps card indexes unique across whole-GPU and MIG
// cards on the same node.
func buildMIGCards(nodeName, model string, profiles []migProfileState, pods []corev1.Pod, workloads map[string]*WorkloadRef, startIndex int) []Card {
	total := 0
	for i := range profiles {
		if profiles[i].allocatable > 0 {
			total += profiles[i].allocatable
		}
	}
	if total == 0 {
		return nil
	}

	cards := make([]Card, 0, total)
	index := startIndex
	for i := range profiles {
		profile := &profiles[i]
		var slots []*Card
		for slice := 0; slice < profile.allocatable; slice++ {
			cards = append(cards, Card{
				Index:      index,
				Model:      model,
				Vendor:     VendorNVIDIA,
				MIGProfile: profile.profile,
			})
			slots = append(slots, &cards[len(cards)-1])
			index++
		}
		for j := range pods {
			pod := &pods[j]
			if pod.Spec.NodeName != nodeName {
				continue
			}
			if pod.Status.Phase != corev1.PodRunning && pod.Status.Phase != corev1.PodPending {
				continue
			}
			for k := range pod.Spec.Containers {
				container := &pod.Spec.Containers[k]
				quantity, ok := container.Resources.Limits[profile.key]
				if !ok {
					continue
				}
				remaining := int(quantity.Value())
				for _, card := range slots {
					if remaining == 0 {
						break
					}
					if card.Owner != nil {
						continue
					}
					attachOwner(card, CardOwner{
						Namespace: pod.Namespace,
						Pod:       pod.Name,
						Container: container.Name,
						Phase:     string(pod.Status.Phase),
						Workload:  workloads[pod.Namespace+"/"+pod.Name],
					}, AttributionInferred)
					remaining--
				}
			}
		}
	}
	return cards
}

// buildCards resolves whole-GPU card ownership in two passes: exact UUID
// matches from the device plugin first, then a positional fill for pods that
// only declare a count. Multiple pods referencing the same UUID share one card
// and every occupant is kept in Owners.
func buildCards(nodeName string, key corev1.ResourceName, total int, model string, pods []corev1.Pod, workloads map[string]*WorkloadRef) []Card {
	if total <= 0 {
		return nil
	}
	cards := make([]Card, 0, total)
	for i := 0; i < total; i++ {
		cards = append(cards, Card{Index: i, Model: model, Vendor: vendorOf(key)})
	}

	claimed := make([]bool, total)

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

	// Pass 1: pin by UUID. Slots come from deterministic linear probing, so
	// two different UUIDs never collide into the same card (false sharing);
	// the same UUID referenced by several pods genuinely shares a card and
	// every occupant is kept.
	uuidSlot := make(map[string]int, len(pending))
	for i := range pending {
		if !pending[i].hasUUID {
			continue
		}
		for _, uuid := range pending[i].uuids {
			slot, seen := uuidSlot[uuid]
			if !seen {
				slot = freeSlot(uuid, claimed)
				if slot < 0 {
					continue // every slot already holds a distinct UUID
				}
				uuidSlot[uuid] = slot
				claimed[slot] = true
				cards[slot].UUID = uuid
			}
			attachOwner(&cards[slot], pending[i].owner, AttributionUUID)
		}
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
			claimed[index] = true
			attachOwner(&cards[index], pending[i].owner, AttributionInferred)
			remaining--
		}
	}

	return cards
}

// attachOwner records a workload holding a card. Owner keeps pointing at the
// first occupant for backward compatibility; Owners carries every occupant, so
// the second tenant of a shared card is kept instead of silently dropped. A
// second distinct occupant marks the card Shared and every occupant vGPU.
func attachOwner(card *Card, owner CardOwner, attribution string) {
	for i := range card.Owners {
		if card.Owners[i].Namespace == owner.Namespace &&
			card.Owners[i].Pod == owner.Pod &&
			card.Owners[i].Container == owner.Container {
			return
		}
	}
	card.Owners = append(card.Owners, owner)
	if len(card.Owners) > 1 {
		card.Shared = true
		for i := range card.Owners {
			card.Owners[i].VGPU = true
		}
	}
	if card.Attribution == "" {
		card.Attribution = attribution
	}
	primary := card.Owners[0]
	card.Owner = &primary
}

// freeSlot deterministically maps a UUID to the first unclaimed slot at or
// after its hash position, keeping the mapping stable for a given card count
// while ensuring distinct UUIDs land on distinct slots.
func freeSlot(uuid string, claimed []bool) int {
	total := len(claimed)
	if total == 0 {
		return -1
	}
	base := uuidHash(uuid) % total
	for probe := 0; probe < total; probe++ {
		index := (base + probe) % total
		if !claimed[index] {
			return index
		}
	}
	return -1
}

// uuidHash is a stable polynomial rolling hash, kept from the original
// slotting so existing deployments do not reshuffle.
func uuidHash(uuid string) int {
	hash := 0
	for _, r := range uuid {
		hash = (hash*31 + int(r)) % 1_000_003
	}
	return hash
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

// collectQueue derives pending GPU workloads from an already-listed pod set.
// workloads may carry a pre-resolved "namespace/pod" map shared with the rest
// of the request; pending pods always request GPUs, so the snapshot's map
// (built from gpuPods) already covers them.
func collectQueue(ctx context.Context, cs *cluster.ClientSet, pods []corev1.Pod, workloads map[string]*WorkloadRef) []QueuedPod {
	var pendingPods []corev1.Pod
	var queued []QueuedPod
	for i := range pods {
		pod := &pods[i]
		if pod.Status.Phase != corev1.PodPending {
			continue
		}
		gpuCount := 0
		for j := range pod.Spec.Containers {
			gpuCount += acceleratorLimit(&pod.Spec.Containers[j])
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
		entry.Blockers = parseQueueBlockers(entry.Message)
		entry.Reason = classifyQueueReason(entry.Message)
		if pod.Spec.PriorityClassName != "" {
			entry.PriorityClass = pod.Spec.PriorityClassName
		}
		if pod.Spec.Priority != nil {
			entry.Priority = *pod.Spec.Priority
		}
		pendingPods = append(pendingPods, *pod)
		queued = append(queued, entry)
	}

	// Only the pending set needs attribution: those are the rows people act on.
	if workloads == nil {
		workloads = resolveWorkloads(ctx, cs, pendingPods)
	}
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
	return queued
}

func classifyQueueReason(message string) QueueReason {
	blockers := parseQueueBlockers(message)
	if len(blockers) == 0 {
		return ReasonUnknown
	}
	primary := blockers[0].Reason
	for _, blocker := range blockers[1:] {
		if queueReasonPriority(blocker.Reason) > queueReasonPriority(primary) {
			primary = blocker.Reason
		}
	}
	return primary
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
