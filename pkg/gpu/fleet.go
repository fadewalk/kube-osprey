package gpu

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
)

const (
	fleetProbeTimeout   = 4 * time.Second
	fleetClusterTimeout = 15 * time.Second
)

// FleetHandler exposes a read-only roll-up across every cluster the signed-in
// user can access. It is deliberately registered outside the cluster-scoped
// middleware group: the fleet itself is the context.
type FleetHandler struct {
	cm *cluster.ClusterManager
}

func NewFleetHandler(cm *cluster.ClusterManager) *FleetHandler {
	return &FleetHandler{cm: cm}
}

// GetFleet probes and summarizes each visible cluster concurrently.
func (h *FleetHandler) GetFleet(c *gin.Context) {
	user := c.MustGet("user").(model.User)
	clients, clientErrors, _ := h.cm.SnapshotState()

	names := make([]string, 0, len(clients)+len(clientErrors))
	seen := make(map[string]struct{}, len(clients)+len(clientErrors))
	for name := range clients {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if rbac.CanAccessCluster(user, name) {
			names = append(names, name)
		}
	}
	for name := range clientErrors {
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if rbac.CanAccessCluster(user, name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	clusters := make([]FleetOverview, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		cs, hasClient := clients[name]
		if !hasClient {
			cs = nil
		}
		errMsg := clientErrors[name]
		wg.Add(1)
		go func(i int, name string, cs *cluster.ClientSet, errMsg string) {
			defer wg.Done()
			clusters[i] = collectFleetCluster(c.Request.Context(), name, cs, errMsg)
		}(i, name, cs, errMsg)
	}
	wg.Wait()

	c.JSON(http.StatusOK, buildFleetReport(clusters))
}

func collectFleetCluster(parent context.Context, name string, cs *cluster.ClientSet, clientErr string) FleetOverview {
	entry := FleetOverview{
		Cluster: name,
		Status:  FleetStatusUnreachable,
		Since:   time.Now().UTC(),
	}
	if cs == nil {
		entry.Error = strings.TrimSpace(clientErr)
		if entry.Error == "" {
			entry.Error = "cluster client is not available"
		}
		return entry
	}
	entry.Version = cs.Version

	probeCtx, cancelProbe := context.WithTimeout(parent, fleetProbeTimeout)
	err := probeFleetCluster(probeCtx, cs)
	cancelProbe()
	if err != nil {
		entry.Error = err.Error()
		return entry
	}

	ctx, cancel := context.WithTimeout(parent, fleetClusterTimeout)
	defer cancel()
	nodes, err := collectNodes(ctx, cs)
	if err != nil {
		entry.Error = err.Error()
		return entry
	}

	entry.Overview = Overview{Nodes: len(nodes)}
	for i := range nodes {
		n := nodes[i]
		entry.Capacity += n.Allocatable
		entry.Allocated += n.Allocated
		entry.Free += n.Free
		if n.Quarantined || !n.Ready {
			entry.QuarantinedNodes++
		} else {
			entry.HealthyNodes++
		}
	}

	diagnosis := collectClusterDiagnosis(ctx, cs, nodes)
	entry.PendingGPUJobs = diagnosis.Summary.PendingGPUJobs
	entry.CriticalFindings = diagnosis.Summary.Critical
	entry.WarningFindings = diagnosis.Summary.Warning
	entry.InfoFindings = diagnosis.Summary.Info
	entry.NodesAffected = diagnosis.Summary.NodesAffected
	entry.WorkloadsAffected = diagnosis.Summary.WorkloadsAffected
	entry.Notes = diagnosis.Notes
	entry.Status = clusterFleetStatus(entry)
	return entry
}

func clusterFleetStatus(entry FleetOverview) string {
	if entry.Error != "" {
		return FleetStatusUnreachable
	}
	if entry.CriticalFindings > 0 || entry.WarningFindings > 0 || len(entry.Notes) > 0 {
		return FleetStatusDegraded
	}
	if entry.QuarantinedNodes > 0 || entry.HealthyNodes < entry.Nodes {
		return FleetStatusDegraded
	}
	return FleetStatusHealthy
}

func probeFleetCluster(ctx context.Context, cs *cluster.ClientSet) error {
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

func buildFleetReport(clusters []FleetOverview) FleetReport {
	if clusters == nil {
		clusters = []FleetOverview{}
	}
	summary := FleetSummary{Clusters: len(clusters)}
	for i := range clusters {
		entry := &clusters[i]
		switch entry.Status {
		case FleetStatusHealthy:
			summary.HealthyClusters++
		case FleetStatusDegraded:
			summary.DegradedClusters++
		default:
			summary.UnreachableClusters++
		}
		summary.Nodes += entry.Nodes
		summary.HealthyNodes += entry.HealthyNodes
		summary.QuarantinedNodes += entry.QuarantinedNodes
		summary.Capacity += entry.Capacity
		summary.Allocated += entry.Allocated
		summary.Free += entry.Free
		summary.PendingGPUJobs += entry.PendingGPUJobs
		summary.CriticalFindings += entry.CriticalFindings
		summary.WarningFindings += entry.WarningFindings
		summary.NodesAffected += entry.NodesAffected
		summary.WorkloadsAffected += entry.WorkloadsAffected
	}

	sort.SliceStable(clusters, func(i, j int) bool {
		a, b := clusters[i], clusters[j]
		if ra, rb := fleetStatusRank(a.Status), fleetStatusRank(b.Status); ra != rb {
			return ra < rb
		}
		if a.CriticalFindings != b.CriticalFindings {
			return a.CriticalFindings > b.CriticalFindings
		}
		if a.WarningFindings != b.WarningFindings {
			return a.WarningFindings > b.WarningFindings
		}
		return a.Cluster < b.Cluster
	})

	return FleetReport{
		GeneratedAt: time.Now().UTC(),
		Summary:     summary,
		Clusters:    clusters,
	}
}

func fleetStatusRank(status string) int {
	switch status {
	case FleetStatusUnreachable:
		return 0
	case FleetStatusDegraded:
		return 1
	default:
		return 2
	}
}
