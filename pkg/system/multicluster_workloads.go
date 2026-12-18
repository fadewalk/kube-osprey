package system

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
	appsv1 "k8s.io/api/apps/v1"
)

type crossClusterWorkloadCluster struct {
	Cluster string `json:"cluster"`
	Desired int32  `json:"desired"`
	Ready   int32  `json:"ready"`
	Status  string `json:"status"`
}

type crossClusterWorkload struct {
	Kind         string                        `json:"kind"`
	Namespace    string                        `json:"namespace"`
	Name         string                        `json:"name"`
	TotalDesired int32                         `json:"totalDesired"`
	TotalReady   int32                         `json:"totalReady"`
	Clusters     []crossClusterWorkloadCluster `json:"clusters"`
}

type crossClusterClusterStatus struct {
	Name  string `json:"name"`
	Error string `json:"error,omitempty"`
}

type crossClusterWorkloadsResponse struct {
	Workloads []crossClusterWorkload      `json:"workloads"`
	Clusters  []crossClusterClusterStatus `json:"clusters"`
}

type workloadRow struct {
	Cluster   string
	Kind      string
	Namespace string
	Name      string
	Desired   int32
	Ready     int32
}

// GetCrossClusterWorkloads aggregates Deployments, StatefulSets and DaemonSets
// with the same namespace/name across every accessible cluster. It is a read
// only placement view: no scheduling or propagation decisions are made here.
func (h *MultiClusterOverviewHandler) GetCrossClusterWorkloads(c *gin.Context) {
	user := c.MustGet("user").(model.User)
	clients, clientErrors, _ := h.cm.SnapshotState()

	names := make([]string, 0, len(clients)+len(clientErrors))
	seen := make(map[string]struct{}, len(clients)+len(clientErrors))
	for name := range clients {
		if !rbac.CanAccessCluster(user, name) {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	for name := range clientErrors {
		if _, ok := seen[name]; ok || !rbac.CanAccessCluster(user, name) {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)

	type clusterOutcome struct {
		rows  []workloadRow
		error string
	}
	outcomes := make([]clusterOutcome, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		cs, hasClient := clients[name]
		if !hasClient {
			outcomes[i].error = clientErrors[name]
			if outcomes[i].error == "" {
				outcomes[i].error = "cluster client is not available"
			}
			continue
		}
		wg.Add(1)
		go func(i int, name string, cs *cluster.ClientSet) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
			defer cancel()
			rows, err := listWorkloadRows(ctx, cs, user, name)
			if err != nil {
				outcomes[i].error = err.Error()
				return
			}
			outcomes[i].rows = rows
		}(i, name, cs)
	}
	wg.Wait()

	allRows := make([]workloadRow, 0)
	clusters := make([]crossClusterClusterStatus, len(names))
	for i, name := range names {
		clusters[i] = crossClusterClusterStatus{Name: name, Error: outcomes[i].error}
		allRows = append(allRows, outcomes[i].rows...)
	}

	c.JSON(http.StatusOK, crossClusterWorkloadsResponse{
		Workloads: aggregateWorkloadRows(allRows),
		Clusters:  clusters,
	})
}

func listWorkloadRows(ctx context.Context, cs *cluster.ClientSet, user model.User, clusterName string) ([]workloadRow, error) {
	var rows []workloadRow

	appendRow := func(row workloadRow) {
		rows = append(rows, row)
	}

	var deployments appsv1.DeploymentList
	if err := cs.K8sClient.List(ctx, &deployments); err != nil {
		return nil, err
	}
	for i := range deployments.Items {
		d := &deployments.Items[i]
		if !rbac.CanAccess(user, string(common.Deployments), string(common.VerbGet), clusterName, d.Namespace) {
			continue
		}
		desired := int32(1)
		if d.Spec.Replicas != nil {
			desired = *d.Spec.Replicas
		}
		appendRow(workloadRow{
			Cluster: clusterName, Kind: "Deployment", Namespace: d.Namespace, Name: d.Name,
			Desired: desired, Ready: d.Status.ReadyReplicas,
		})
	}

	var statefulSets appsv1.StatefulSetList
	if err := cs.K8sClient.List(ctx, &statefulSets); err != nil {
		return nil, err
	}
	for i := range statefulSets.Items {
		s := &statefulSets.Items[i]
		if !rbac.CanAccess(user, string(common.StatefulSets), string(common.VerbGet), clusterName, s.Namespace) {
			continue
		}
		desired := int32(1)
		if s.Spec.Replicas != nil {
			desired = *s.Spec.Replicas
		}
		appendRow(workloadRow{
			Cluster: clusterName, Kind: "StatefulSet", Namespace: s.Namespace, Name: s.Name,
			Desired: desired, Ready: s.Status.ReadyReplicas,
		})
	}

	var daemonSets appsv1.DaemonSetList
	if err := cs.K8sClient.List(ctx, &daemonSets); err != nil {
		return nil, err
	}
	for i := range daemonSets.Items {
		d := &daemonSets.Items[i]
		if !rbac.CanAccess(user, string(common.DaemonSets), string(common.VerbGet), clusterName, d.Namespace) {
			continue
		}
		appendRow(workloadRow{
			Cluster: clusterName, Kind: "DaemonSet", Namespace: d.Namespace, Name: d.Name,
			Desired: d.Status.DesiredNumberScheduled, Ready: d.Status.NumberReady,
		})
	}

	return rows, nil
}

func aggregateWorkloadRows(rows []workloadRow) []crossClusterWorkload {
	type workloadKey struct {
		kind, namespace, name string
	}
	byKey := make(map[workloadKey]*crossClusterWorkload)
	for _, row := range rows {
		key := workloadKey{kind: row.Kind, namespace: row.Namespace, name: row.Name}
		item, ok := byKey[key]
		if !ok {
			item = &crossClusterWorkload{Kind: row.Kind, Namespace: row.Namespace, Name: row.Name}
			byKey[key] = item
		}
		item.Clusters = append(item.Clusters, crossClusterWorkloadCluster{
			Cluster: row.Cluster,
			Desired: row.Desired,
			Ready:   row.Ready,
			Status:  workloadClusterStatus(row.Desired, row.Ready),
		})
		item.TotalDesired += row.Desired
		item.TotalReady += row.Ready
	}

	workloads := make([]crossClusterWorkload, 0, len(byKey))
	for _, item := range byKey {
		workloads = append(workloads, *item)
	}
	// Put workloads that are not fully ready anywhere first so the page is
	// useful during an incident; then sort by namespace/name for stable output.
	sort.SliceStable(workloads, func(i, j int) bool {
		hi, hj := workloadNeedsAttention(workloads[i]), workloadNeedsAttention(workloads[j])
		if hi != hj {
			return hi
		}
		if workloads[i].Namespace != workloads[j].Namespace {
			return workloads[i].Namespace < workloads[j].Namespace
		}
		if workloads[i].Name != workloads[j].Name {
			return workloads[i].Name < workloads[j].Name
		}
		return workloads[i].Kind < workloads[j].Kind
	})
	return workloads
}

func workloadNeedsAttention(w crossClusterWorkload) bool {
	for _, c := range w.Clusters {
		if c.Status != "healthy" {
			return true
		}
	}
	return false
}

func workloadClusterStatus(desired, ready int32) string {
	if desired <= 0 || ready >= desired {
		return "healthy"
	}
	if ready == 0 {
		return "degraded"
	}
	return "progressing"
}
