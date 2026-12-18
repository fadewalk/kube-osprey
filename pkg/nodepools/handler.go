package nodepools

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/gin-gonic/gin"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// LabelKey is the node label that backs a pool. It is intentionally a plain
// label rather than a CRD so workloads can consume it with nodeSelector without
// installing anything extra.
const LabelKey = "kube-osprey.io/node-pool"

// UnassignedPool groups nodes that carry no pool label. It is computed, never
// written back to the cluster.
const UnassignedPool = "__unassigned__"

var poolNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

type NodeRef struct {
	Name         string   `json:"name"`
	Ready        bool     `json:"ready"`
	Schedulable  bool     `json:"schedulable"`
	Roles        []string `json:"roles"`
	CPU          string   `json:"cpu"`
	Memory       string   `json:"memory"`
	PodCapacity  string   `json:"podCapacity"`
	KubeletVer   string   `json:"kubeletVersion"`
	InternalAddr string   `json:"internalAddress"`
}

type Pool struct {
	Name        string    `json:"name"`
	NodeCount   int       `json:"nodeCount"`
	ReadyCount  int       `json:"readyCount"`
	CPU         string    `json:"cpu"`
	Memory      string    `json:"memory"`
	PodCapacity string    `json:"podCapacity"`
	Versions    []string  `json:"versions"`
	Nodes       []NodeRef `json:"nodes"`
	Unassigned  bool      `json:"unassigned"`
}

type ListResponse struct {
	LabelKey string `json:"labelKey"`
	Pools    []Pool `json:"pools"`
}

func nodeRoles(node *corev1.Node) []string {
	const prefix = "node-role.kubernetes.io/"
	roles := make([]string, 0, 3)
	for key := range node.Labels {
		if strings.HasPrefix(key, prefix) {
			if role := strings.TrimPrefix(key, prefix); role != "" {
				roles = append(roles, role)
			}
		}
	}
	sort.Strings(roles)
	if len(roles) == 0 {
		return []string{"worker"}
	}
	return roles
}

func isNodeReady(node *corev1.Node) bool {
	for _, condition := range node.Status.Conditions {
		if condition.Type == corev1.NodeReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

func internalAddress(node *corev1.Node) string {
	for _, address := range node.Status.Addresses {
		if address.Type == corev1.NodeInternalIP {
			return address.Address
		}
	}
	return ""
}

func nodeRef(node *corev1.Node) NodeRef {
	capacity := node.Status.Capacity
	return NodeRef{
		Name:         node.Name,
		Ready:        isNodeReady(node),
		Schedulable:  !node.Spec.Unschedulable,
		Roles:        nodeRoles(node),
		CPU:          capacity.Cpu().String(),
		Memory:       capacity.Memory().String(),
		PodCapacity:  capacity.Pods().String(),
		KubeletVer:   node.Status.NodeInfo.KubeletVersion,
		InternalAddr: internalAddress(node),
	}
}

// ListNodePools groups every node by its pool label. Ordering is stable so the
// console table does not jump between refreshes.
func ListNodePools(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)

	var nodes corev1.NodeList
	if err := cs.K8sClient.List(c.Request.Context(), &nodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list nodes: " + err.Error()})
		return
	}

	grouped := map[string][]corev1.Node{}
	for i := range nodes.Items {
		node := nodes.Items[i]
		name := strings.TrimSpace(node.Labels[LabelKey])
		if name == "" {
			name = UnassignedPool
		}
		grouped[name] = append(grouped[name], node)
	}

	names := make([]string, 0, len(grouped))
	for name := range grouped {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i] == UnassignedPool {
			return false
		}
		if names[j] == UnassignedPool {
			return true
		}
		return names[i] < names[j]
	})

	pools := make([]Pool, 0, len(names))
	for _, name := range names {
		members := grouped[name]
		sort.Slice(members, func(i, j int) bool { return members[i].Name < members[j].Name })

		pool := Pool{
			Name:       name,
			Unassigned: name == UnassignedPool,
			Nodes:      make([]NodeRef, 0, len(members)),
		}
		var cpuMillis int64
		var memoryBytes int64
		var podCount int64
		versions := map[string]struct{}{}
		for i := range members {
			node := &members[i]
			ref := nodeRef(node)
			pool.Nodes = append(pool.Nodes, ref)
			if ref.Ready {
				pool.ReadyCount++
			}
			cpuMillis += node.Status.Capacity.Cpu().MilliValue()
			memoryBytes += node.Status.Capacity.Memory().Value()
			podCount += node.Status.Capacity.Pods().Value()
			if ref.KubeletVer != "" {
				versions[ref.KubeletVer] = struct{}{}
			}
		}
		pool.NodeCount = len(members)
		pool.CPU = formatCPU(cpuMillis)
		pool.Memory = formatMemory(memoryBytes)
		pool.PodCapacity = fmt.Sprintf("%d", podCount)
		pool.Versions = make([]string, 0, len(versions))
		for version := range versions {
			pool.Versions = append(pool.Versions, version)
		}
		sort.Strings(pool.Versions)
		pools = append(pools, pool)
	}

	c.JSON(http.StatusOK, ListResponse{LabelKey: LabelKey, Pools: pools})
}

func formatCPU(millis int64) string {
	if millis%1000 == 0 {
		return fmt.Sprintf("%d", millis/1000)
	}
	return fmt.Sprintf("%.1f", float64(millis)/1000)
}

func formatMemory(bytes int64) string {
	const (
		ki = 1024
		mi = ki * 1024
		gi = mi * 1024
	)
	switch {
	case bytes == 0:
		return "0"
	case bytes%gi == 0:
		return fmt.Sprintf("%dGi", bytes/gi)
	case bytes%mi == 0:
		return fmt.Sprintf("%dMi", bytes/mi)
	default:
		return fmt.Sprintf("%dKi", bytes/ki)
	}
}

func validatePoolName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return fmt.Errorf("pool name is required")
	}
	if len(trimmed) > 63 {
		return fmt.Errorf("pool name must be 63 characters or fewer")
	}
	if trimmed == UnassignedPool {
		return fmt.Errorf("%s is reserved", UnassignedPool)
	}
	if !poolNamePattern.MatchString(trimmed) {
		return fmt.Errorf("pool name must be lowercase alphanumeric or '-', and start/end with an alphanumeric")
	}
	return nil
}

// setPoolLabel writes or clears the pool label on one node.
func setPoolLabel(c *gin.Context, cs *cluster.ClientSet, nodeName, pool string) error {
	ctx := c.Request.Context()
	var node corev1.Node
	if err := cs.K8sClient.Get(ctx, types.NamespacedName{Name: nodeName}, &node); err != nil {
		return fmt.Errorf("node %s: %w", nodeName, err)
	}
	patch := client.MergeFrom(node.DeepCopy())
	if node.Labels == nil {
		node.Labels = map[string]string{}
	}
	if pool == "" {
		delete(node.Labels, LabelKey)
	} else {
		node.Labels[LabelKey] = pool
	}
	return cs.K8sClient.Patch(ctx, &node, patch)
}

type createPoolRequest struct {
	Name  string   `json:"name"`
	Nodes []string `json:"nodes"`
}

// CreateNodePool labels the given nodes with a new pool name.
func CreateNodePool(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	var body createPoolRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if err := validatePoolName(body.Name); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(body.Nodes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "select at least one node"})
		return
	}

	name := strings.TrimSpace(body.Name)
	applied := make([]string, 0, len(body.Nodes))
	for _, nodeName := range body.Nodes {
		nodeName = strings.TrimSpace(nodeName)
		if nodeName == "" {
			continue
		}
		if err := setPoolLabel(c, cs, nodeName, name); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   err.Error(),
				"applied": applied,
			})
			return
		}
		applied = append(applied, nodeName)
	}
	c.JSON(http.StatusOK, gin.H{"name": name, "nodes": applied})
}

type updatePoolRequest struct {
	AddNodes    []string `json:"addNodes"`
	RemoveNodes []string `json:"removeNodes"`
}

// UpdateNodePool moves nodes in or out of an existing pool. Removing keeps the
// node in the cluster, it only drops the label.
func UpdateNodePool(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	name := strings.TrimSpace(c.Param("name"))
	if name == "" || name == UnassignedPool {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid pool"})
		return
	}
	var body updatePoolRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	if len(body.AddNodes) == 0 && len(body.RemoveNodes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to change"})
		return
	}

	for _, nodeName := range body.AddNodes {
		if err := setPoolLabel(c, cs, strings.TrimSpace(nodeName), name); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "stage": "add"})
			return
		}
	}
	for _, nodeName := range body.RemoveNodes {
		if err := setPoolLabel(c, cs, strings.TrimSpace(nodeName), ""); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "stage": "remove"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"name":   name,
		"added":  len(body.AddNodes),
		"remove": len(body.RemoveNodes),
	})
}

// DeleteNodePool drops the pool label from every node that carries it.
func DeleteNodePool(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	name := strings.TrimSpace(c.Param("name"))
	if name == "" || name == UnassignedPool {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid pool"})
		return
	}

	var nodes corev1.NodeList
	if err := cs.K8sClient.List(
		c.Request.Context(),
		&nodes,
		client.MatchingLabels{LabelKey: name},
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list nodes: " + err.Error()})
		return
	}
	cleared := make([]string, 0, len(nodes.Items))
	for i := range nodes.Items {
		nodeName := nodes.Items[i].Name
		if err := setPoolLabel(c, cs, nodeName, ""); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "cleared": cleared})
			return
		}
		cleared = append(cleared, nodeName)
	}
	c.JSON(http.StatusOK, gin.H{"name": name, "clearedNodes": cleared})
}

// AvailableNodes returns every node with its current pool so the create dialog
// can show what is already taken.
func AvailableNodes(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	var nodes corev1.NodeList
	if err := cs.K8sClient.List(c.Request.Context(), &nodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list nodes: " + err.Error()})
		return
	}
	type nodeOption struct {
		Name        string   `json:"name"`
		Pool        string   `json:"pool"`
		Ready       bool     `json:"ready"`
		Schedulable bool     `json:"schedulable"`
		Roles       []string `json:"roles"`
	}
	options := make([]nodeOption, 0, len(nodes.Items))
	for i := range nodes.Items {
		node := &nodes.Items[i]
		options = append(options, nodeOption{
			Name:        node.Name,
			Pool:        node.Labels[LabelKey],
			Ready:       isNodeReady(node),
			Schedulable: !node.Spec.Unschedulable,
			Roles:       nodeRoles(node),
		})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Name < options[j].Name })
	c.JSON(http.StatusOK, gin.H{"labelKey": LabelKey, "nodes": options})
}
