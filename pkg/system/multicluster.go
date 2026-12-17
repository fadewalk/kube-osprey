package system

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
	v1 "k8s.io/api/core/v1"
)

type MultiClusterOverviewHandler struct {
	cm     *cluster.ClusterManager
	mu     sync.Mutex
	states map[string]clusterConditionState
}

func NewMultiClusterOverviewHandler(cm *cluster.ClusterManager) *MultiClusterOverviewHandler {
	return &MultiClusterOverviewHandler{
		cm:     cm,
		states: make(map[string]clusterConditionState),
	}
}

const conditionTypeReady = "Ready"

// Condition reasons follow the vocabulary operators already know from kubelet
// and Karmada cluster conditions: Ready=True is healthy, Ready=False with
// NodesNotReady/NoNodes is degraded, everything else is treated as unreachable.
const (
	reasonClusterReady        = "ClusterReady"
	reasonNodesNotReady       = "NodesNotReady"
	reasonNoNodes             = "NoNodes"
	reasonClusterUnreachable  = "ClusterUnreachable"
	reasonClusterAgentWaiting = "ClusterAgentWaiting"
	reasonListFailed          = "ListFailed"
)

type clusterCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	Message            string `json:"message,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime"`
}

// clusterConditionState remembers when a cluster entered its current
// condition so the UI can show how long it has been unreachable or degraded.
// It lives in memory and resets on restart, which is acceptable for a derived
// overview signal.
type clusterConditionState struct {
	key   string
	since time.Time
}

type clusterOverviewSummary struct {
	Name          string           `json:"name"`
	Status        string           `json:"status"`
	Condition     clusterCondition `json:"condition"`
	Error         string           `json:"error,omitempty"`
	Version       string           `json:"version,omitempty"`
	TotalNodes    int              `json:"totalNodes"`
	ReadyNodes    int              `json:"readyNodes"`
	TotalPods     int              `json:"totalPods"`
	RunningPods   int              `json:"runningPods"`
	TotalNS       int              `json:"totalNamespaces"`
	TotalServices int              `json:"totalServices"`
}

// GetMultiClusterOverview aggregates a light per-cluster summary across every
// enabled cluster the user may access. Clusters that never produced a client
// (connection refused, cluster agent still waiting) are included from the
// manager error table instead of disappearing from the overview; unreachable
// clusters report a Ready=False condition instead of failing the response.
func (h *MultiClusterOverviewHandler) GetMultiClusterOverview(c *gin.Context) {
	user := c.MustGet("user").(model.User)
	clients, clientErrors, _ := h.cm.SnapshotState()

	allNames := make(map[string]struct{}, len(clients)+len(clientErrors))
	visible := make(map[string]struct{}, len(clients)+len(clientErrors))
	for name := range clients {
		allNames[name] = struct{}{}
		if rbac.CanAccessCluster(user, name) {
			visible[name] = struct{}{}
		}
	}
	for name := range clientErrors {
		allNames[name] = struct{}{}
		if _, hasClient := clients[name]; hasClient {
			continue
		}
		if rbac.CanAccessCluster(user, name) {
			visible[name] = struct{}{}
		}
	}

	names := make([]string, 0, len(visible))
	for name := range visible {
		names = append(names, name)
	}
	sort.Strings(names)

	summaries := make([]clusterOverviewSummary, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			cs, ok := clients[name]
			if !ok {
				summaries[i] = unreachableClusterSummary(name, clientErrors[name])
				return
			}
			summaries[i] = summarizeCluster(c.Request.Context(), cs, name)
		}(i, name)
	}
	wg.Wait()

	now := time.Now()
	for i := range summaries {
		summaries[i].Condition = h.stampCondition(summaries[i].Name, summaries[i].Condition, now)
	}
	h.pruneStates(allNames)

	sort.SliceStable(summaries, func(i, j int) bool {
		si, sj := conditionSeverity(summaries[i].Condition), conditionSeverity(summaries[j].Condition)
		if si != sj {
			return si < sj
		}
		return summaries[i].Name < summaries[j].Name
	})

	c.JSON(http.StatusOK, summaries)
}

func unreachableClusterSummary(name, errMsg string) clusterOverviewSummary {
	reason := reasonClusterUnreachable
	if strings.Contains(strings.ToLower(errMsg), "cluster agent") {
		reason = reasonClusterAgentWaiting
	}
	if errMsg == "" {
		errMsg = "cluster client is not available"
	}
	return clusterOverviewSummary{
		Name:   name,
		Status: "error",
		Error:  errMsg,
		Condition: clusterCondition{
			Type:    conditionTypeReady,
			Status:  "False",
			Reason:  reason,
			Message: errMsg,
		},
	}
}

func summarizeCluster(ctx context.Context, cs *cluster.ClientSet, name string) clusterOverviewSummary {
	summary := clusterOverviewSummary{Name: name, Status: "ok", Version: cs.Version}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	// Probe the API server directly before reading cached objects: informer
	// caches keep answering from memory after a cluster becomes unreachable, so
	// cached counts alone cannot tell a live cluster from a dead one.
	probeCtx, probeCancel := context.WithTimeout(ctx, 5*time.Second)
	probeErr := probeClusterAPIServer(probeCtx, cs)
	probeCancel()
	if probeErr != nil {
		summary.Status = "error"
		summary.Error = probeErr.Error()
		summary.Condition = clusterCondition{
			Type:    conditionTypeReady,
			Status:  "False",
			Reason:  reasonClusterUnreachable,
			Message: summary.Error,
		}
		return summary
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	// One failing list marks the cluster degraded but keeps partial counts.
	fail := func(err error) {
		if err != nil {
			mu.Lock()
			summary.Status = "error"
			if summary.Error == "" {
				summary.Error = err.Error()
			}
			mu.Unlock()
		}
	}

	wg.Add(3)
	go func() {
		defer wg.Done()
		var nodes v1.NodeList
		if err := cs.K8sClient.List(ctx, &nodes); err != nil {
			fail(err)
			return
		}
		mu.Lock()
		summary.TotalNodes = len(nodes.Items)
		mu.Unlock()
		for i := range nodes.Items {
			for _, cond := range nodes.Items[i].Status.Conditions {
				if cond.Type == v1.NodeReady && cond.Status == v1.ConditionTrue {
					mu.Lock()
					summary.ReadyNodes++
					mu.Unlock()
					break
				}
			}
		}
	}()
	go func() {
		defer wg.Done()
		var pods v1.PodList
		if err := cs.K8sClient.List(ctx, &pods); err != nil {
			fail(err)
			return
		}
		running := 0
		for i := range pods.Items {
			phase := pods.Items[i].Status.Phase
			if phase != v1.PodSucceeded && phase != v1.PodFailed {
				running++
			}
		}
		mu.Lock()
		summary.TotalPods = len(pods.Items)
		summary.RunningPods = running
		mu.Unlock()
	}()
	go func() {
		defer wg.Done()
		var namespaces v1.NamespaceList
		var services v1.ServiceList
		var wg2 sync.WaitGroup
		wg2.Add(2)
		go func() {
			defer wg2.Done()
			if err := cs.K8sClient.List(ctx, &namespaces); err != nil {
				fail(err)
				return
			}
			mu.Lock()
			summary.TotalNS = len(namespaces.Items)
			mu.Unlock()
		}()
		go func() {
			defer wg2.Done()
			if err := cs.K8sClient.List(ctx, &services); err != nil {
				fail(err)
				return
			}
			mu.Lock()
			summary.TotalServices = len(services.Items)
			mu.Unlock()
		}()
		wg2.Wait()
	}()
	wg.Wait()

	if summary.Status == "error" {
		summary.Condition = clusterCondition{
			Type:    conditionTypeReady,
			Status:  "False",
			Reason:  reasonListFailed,
			Message: summary.Error,
		}
		return summary
	}
	summary.Condition = nodeCondition(summary.TotalNodes, summary.ReadyNodes)
	return summary
}

func probeClusterAPIServer(ctx context.Context, cs *cluster.ClientSet) error {
	if cs == nil || cs.K8sClient == nil || cs.K8sClient.ClientSet == nil {
		return errors.New("kubernetes client is not initialized")
	}
	body, err := cs.K8sClient.ClientSet.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return errors.New("empty version response")
	}
	return nil
}

func nodeCondition(totalNodes, readyNodes int) clusterCondition {
	switch {
	case totalNodes == 0:
		return clusterCondition{
			Type:    conditionTypeReady,
			Status:  "False",
			Reason:  reasonNoNodes,
			Message: "cluster has no nodes",
		}
	case readyNodes < totalNodes:
		return clusterCondition{
			Type:    conditionTypeReady,
			Status:  "False",
			Reason:  reasonNodesNotReady,
			Message: fmt.Sprintf("%d of %d nodes not ready", totalNodes-readyNodes, totalNodes),
		}
	default:
		return clusterCondition{
			Type:   conditionTypeReady,
			Status: "True",
			Reason: reasonClusterReady,
		}
	}
}

// conditionSeverity orders the overview: unreachable first, degraded next,
// ready last.
func conditionSeverity(cond clusterCondition) int {
	if cond.Status == "True" {
		return 2
	}
	switch cond.Reason {
	case reasonNodesNotReady, reasonNoNodes:
		return 1
	default:
		return 0
	}
}

// stampCondition records the first time a cluster entered its current
// (Status, Reason) pair so LastTransitionTime stays stable across refreshes.
func (h *MultiClusterOverviewHandler) stampCondition(name string, cond clusterCondition, now time.Time) clusterCondition {
	if cond.Type == "" {
		cond.Type = conditionTypeReady
	}
	key := cond.Status + "|" + cond.Reason

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.states == nil {
		h.states = make(map[string]clusterConditionState)
	}
	state, ok := h.states[name]
	if !ok || state.key != key {
		state = clusterConditionState{key: key, since: now}
		h.states[name] = state
	}
	cond.LastTransitionTime = state.since.UTC().Format(time.RFC3339)
	return cond
}

// pruneStates drops condition history for clusters that no longer exist in the
// cluster manager (not for clusters hidden from the current user by RBAC).
func (h *MultiClusterOverviewHandler) pruneStates(existing map[string]struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for name := range h.states {
		if _, ok := existing[name]; !ok {
			delete(h.states, name)
		}
	}
}
