package gpu

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/gin-gonic/gin"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Queueing and gang scheduling live in two very different places depending on
// the cluster: Kueue owns quota admission as a SIG project, Volcano owns
// PodGroups. Both answer the same question a GPU page cannot — "this job is
// pending, is it waiting for cards or for permission?" — so they are read
// together and reported side by side.
const (
	kueueGroup   = "kueue.x-k8s.io"
	volcanoGroup = "scheduling.volcano.sh"

	// maxSchedulingRows keeps the payload bounded on clusters with thousands of
	// queued workloads; the page is for spotting the head of the queue, not for
	// exporting it.
	maxSchedulingRows = 100
)

// SchedulingReport is what the page renders: quota water levels plus the jobs
// stuck behind them.
type SchedulingReport struct {
	Kueue   *KueueReport   `json:"kueue,omitempty"`
	Volcano *VolcanoReport `json:"volcano,omitempty"`
	// Notes explains why an integration is missing, in words a user can act on.
	Notes []string `json:"notes,omitempty"`
}

// KueueReport summarises quota admission.
type KueueReport struct {
	Version       string             `json:"version"`
	ClusterQueues []ClusterQueueUse  `json:"clusterQueues"`
	Pending       []QueuedWorkload   `json:"pending"`
	LocalQueues   []LocalQueueStatus `json:"localQueues,omitempty"`
}

// ClusterQueueUse is one ClusterQueue's water level. Numbers stay in the
// resource's own unit (cards, cores, bytes) and are never summed across
// resources.
type ClusterQueueUse struct {
	Name      string        `json:"name"`
	Flavors   []FlavorUsage `json:"flavors,omitempty"`
	Pending   int64         `json:"pending"`
	Admitting int64         `json:"admitting"`
	Stopped   bool          `json:"stopped,omitempty"`
	Condition string        `json:"condition,omitempty"`
}

// FlavorUsage is the reserved-versus-borrowed split for one flavor.
type FlavorUsage struct {
	Name      string           `json:"name"`
	Resources []ResourceAmount `json:"resources"`
}

// ResourceAmount is one resource inside a flavor. Total is what the queue is
// using right now, Borrowed the part it took from other queues' quota.
type ResourceAmount struct {
	Name     string `json:"name"`
	Total    string `json:"total"`
	Borrowed string `json:"borrowed,omitempty"`
}

// LocalQueueStatus is the namespace-facing queue and how much it is holding.
type LocalQueueStatus struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Cluster   string `json:"clusterQueue,omitempty"`
	Pending   int64  `json:"pending"`
	Admitting int64  `json:"admitting"`
}

// QueuedWorkload is a Kueue workload that has not been admitted yet.
type QueuedWorkload struct {
	Namespace    string `json:"namespace"`
	Name         string `json:"name"`
	LocalQueue   string `json:"localQueue,omitempty"`
	ClusterQueue string `json:"clusterQueue,omitempty"`
	Priority     int64  `json:"priority,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Message      string `json:"message,omitempty"`
	Age          string `json:"age,omitempty"`
}

// VolcanoReport summarises gang scheduling state.
type VolcanoReport struct {
	Version   string           `json:"version"`
	PodGroups []PodGroupStatus `json:"podGroups"`
}

// PodGroupStatus is one gang. Running versus MinMember is the whole point: a
// gang at 3/4 is invisible in a pod list but explains why nothing starts.
type PodGroupStatus struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Phase     string `json:"phase,omitempty"`
	MinMember int64  `json:"minMember"`
	Running   int64  `json:"running"`
	Queue     string `json:"queue,omitempty"`
	Age       string `json:"age,omitempty"`
	// Ready is true only when the gang has met its minimum, so the UI can
	// highlight the ones that never will without intervention.
	Ready bool `json:"ready"`
}

// GetScheduling reports queue and gang state for clusters that run Kueue or
// Volcano. A cluster with neither gets an empty report plus a note — never an
// error, because that is the common case.
func (h *Handler) GetScheduling(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, collectScheduling(c.Request.Context(), cs))
}

func collectScheduling(ctx context.Context, cs *cluster.ClientSet) SchedulingReport {
	report := SchedulingReport{}
	if cs == nil || cs.DynamicClient == nil {
		report.Notes = append(report.Notes, "dynamic client unavailable")
		return report
	}

	if kueue, err := collectKueue(ctx, cs); err != nil {
		report.Notes = append(report.Notes, "kueue: "+err.Error())
	} else if kueue != nil {
		report.Kueue = kueue
	}
	if volcano, err := collectVolcano(ctx, cs); err != nil {
		report.Notes = append(report.Notes, "volcano: "+err.Error())
	} else if volcano != nil {
		report.Volcano = volcano
	}
	if report.Kueue == nil && report.Volcano == nil && len(report.Notes) == 0 {
		report.Notes = append(report.Notes, "neither Kueue nor Volcano is installed")
	}
	return report
}

func collectKueue(ctx context.Context, cs *cluster.ClientSet) (*KueueReport, error) {
	groupVersion, ok := preferredGroupVersion(cs, kueueGroup)
	if !ok {
		return nil, nil
	}
	cqResource, err := resolveGVR(cs, groupVersion, "ClusterQueue")
	if err != nil {
		return nil, err
	}
	report := &KueueReport{Version: groupVersion}

	clusterQueues, err := cs.DynamicClient.Resource(cqResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for i := range clusterQueues.Items {
		item := &clusterQueues.Items[i]
		use := ClusterQueueUse{
			Name:      item.GetName(),
			Pending:   intField(item.Object, "status", "pendingWorkloads"),
			Admitting: intField(item.Object, "status", "admittingWorkloads"),
			Stopped:   isHeld(stringField(item.Object, "spec", "stopPolicy")),
			Condition: kueueCondition(item),
		}
		// v1beta2 renamed flavorsUsage to flavorsReservation; try both so a
		// cluster upgrade does not silently blank the page.
		for _, key := range []string{"flavorsUsage", "flavorsReservation"} {
			flavors, found, _ := unstructured.NestedSlice(item.Object, "status", key)
			if !found {
				continue
			}
			use.Flavors = parseFlavors(flavors)
			break
		}
		report.ClusterQueues = append(report.ClusterQueues, use)
	}

	if wlResource, werr := resolveGVR(cs, groupVersion, "Workload"); werr == nil {
		workloads, lerr := cs.DynamicClient.Resource(wlResource).List(ctx, metav1.ListOptions{})
		if lerr == nil {
			for i := range workloads.Items {
				item := &workloads.Items[i]
				if workloadAdmitted(item) {
					continue
				}
				entry := QueuedWorkload{
					Namespace:    item.GetNamespace(),
					Name:         item.GetName(),
					LocalQueue:   stringField(item.Object, "spec", "queueName"),
					ClusterQueue: stringField(item.Object, "status", "clusterQueue"),
					Priority:     intField(item.Object, "spec", "priority"),
					Message:      workloadMessage(item),
					Age:          ageOf(item.GetCreationTimestamp().Time),
				}
				entry.Reason = workloadReason(item)
				report.Pending = append(report.Pending, entry)
			}
		}
	}

	if lqResource, lerr := resolveGVR(cs, groupVersion, "LocalQueue"); lerr == nil {
		if queues, lerr := cs.DynamicClient.Resource(lqResource).List(ctx, metav1.ListOptions{}); lerr == nil {
			for i := range queues.Items {
				item := &queues.Items[i]
				report.LocalQueues = append(report.LocalQueues, LocalQueueStatus{
					Namespace: item.GetNamespace(),
					Name:      item.GetName(),
					Cluster:   stringField(item.Object, "spec", "clusterQueue"),
					Pending:   intField(item.Object, "status", "pendingWorkloads"),
					Admitting: intField(item.Object, "status", "admittingWorkloads"),
				})
			}
		}
	}

	sort.Slice(report.ClusterQueues, func(i, j int) bool {
		return report.ClusterQueues[i].Name < report.ClusterQueues[j].Name
	})
	sort.Slice(report.Pending, func(i, j int) bool {
		if report.Pending[i].Priority != report.Pending[j].Priority {
			return report.Pending[i].Priority > report.Pending[j].Priority
		}
		return report.Pending[i].Age > report.Pending[j].Age
	})
	report.Pending = truncate(report.Pending)
	return report, nil
}

func collectVolcano(ctx context.Context, cs *cluster.ClientSet) (*VolcanoReport, error) {
	groupVersion, ok := preferredGroupVersion(cs, volcanoGroup)
	if !ok {
		return nil, nil
	}
	resource, err := resolveGVR(cs, groupVersion, "PodGroup")
	if err != nil {
		return nil, err
	}
	groups, err := cs.DynamicClient.Resource(resource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	report := &VolcanoReport{Version: groupVersion}
	for i := range groups.Items {
		item := &groups.Items[i]
		minMember := intField(item.Object, "spec", "minMember")
		running := intField(item.Object, "status", "running")
		phase := stringField(item.Object, "status", "phase")
		report.PodGroups = append(report.PodGroups, PodGroupStatus{
			Namespace: item.GetNamespace(),
			Name:      item.GetName(),
			Phase:     phase,
			MinMember: minMember,
			Running:   running,
			Queue:     stringField(item.Object, "spec", "queue"),
			Age:       ageOf(item.GetCreationTimestamp().Time),
			// Completed gangs are finished, not stuck; only live ones can be
			// "not ready".
			Ready: running >= minMember || strings.EqualFold(phase, "Completed"),
		})
	}
	sort.Slice(report.PodGroups, func(i, j int) bool {
		if report.PodGroups[i].Ready != report.PodGroups[j].Ready {
			return !report.PodGroups[i].Ready
		}
		return report.PodGroups[i].Namespace+report.PodGroups[i].Name < report.PodGroups[j].Namespace+report.PodGroups[j].Name
	})
	if len(report.PodGroups) > maxSchedulingRows {
		report.PodGroups = report.PodGroups[:maxSchedulingRows]
	}
	return report, nil
}

// preferredGroupVersion returns the version discovery ranks first for a group,
// so a cluster on v1beta2 is read as v1beta2 instead of whatever we coded.
// Discovery answers are served through the short-TTL cache.
func preferredGroupVersion(cs *cluster.ClientSet, group string) (string, bool) {
	groups, err := cachedServerGroups(cs)
	if err != nil {
		return "", false
	}
	for i := range groups.Groups {
		if groups.Groups[i].Name != group {
			continue
		}
		versions := groups.Groups[i].Versions
		if len(versions) == 0 {
			return "", false
		}
		return versions[0].GroupVersion, true
	}
	return "", false
}

func parseFlavors(raw []interface{}) []FlavorUsage {
	out := make([]FlavorUsage, 0, len(raw))
	for _, entry := range raw {
		flavor, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		use := FlavorUsage{Name: stringField(flavor, "name")}
		resources, _ := flavor["resources"].([]interface{})
		for _, resEntry := range resources {
			res, ok := resEntry.(map[string]interface{})
			if !ok {
				continue
			}
			use.Resources = append(use.Resources, ResourceAmount{
				Name:     stringField(res, "name"),
				Total:    stringField(res, "total"),
				Borrowed: stringField(res, "borrowed"),
			})
		}
		out = append(out, use)
	}
	return out
}

func kueueCondition(item *unstructured.Unstructured) string {
	conditions, found, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	if !found {
		return ""
	}
	for _, entry := range conditions {
		cond, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if stringField(cond, "type") != "Active" {
			continue
		}
		if stringField(cond, "status") == "True" {
			return ""
		}
		return firstNonEmpty(stringField(cond, "reason"), stringField(cond, "message"), "inactive")
	}
	return ""
}

func workloadAdmitted(item *unstructured.Unstructured) bool {
	conditions, found, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	if !found {
		return false
	}
	for _, entry := range conditions {
		cond, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		if stringField(cond, "type") == "Admitted" && stringField(cond, "status") == "True" {
			return true
		}
	}
	return false
}

func workloadReason(item *unstructured.Unstructured) string {
	conditions, found, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	if !found {
		return ""
	}
	for _, entry := range conditions {
		cond, ok := entry.(map[string]interface{})
		if !ok || stringField(cond, "status") != "False" {
			continue
		}
		if stringField(cond, "type") == "QuotaReserved" {
			return firstNonEmpty(stringField(cond, "reason"), stringField(cond, "message"))
		}
	}
	return ""
}

func workloadMessage(item *unstructured.Unstructured) string {
	conditions, found, _ := unstructured.NestedSlice(item.Object, "status", "conditions")
	if !found {
		return ""
	}
	for _, entry := range conditions {
		cond, ok := entry.(map[string]interface{})
		if !ok || stringField(cond, "status") != "False" {
			continue
		}
		if stringField(cond, "type") == "QuotaReserved" {
			return stringField(cond, "message")
		}
	}
	return ""
}

func stringField(obj map[string]interface{}, fields ...string) string {
	value, _, _ := unstructured.NestedString(obj, fields...)
	return value
}

func intField(obj map[string]interface{}, fields ...string) int64 {
	value, found, _ := unstructured.NestedInt64(obj, fields...)
	if found {
		return value
	}
	return 0
}

// isHeld reports a queue paused on purpose. "None" is the explicit running
// state, so an empty check would call a healthy queue stopped.
func isHeld(stopPolicy string) bool {
	return stopPolicy == "Hold" || stopPolicy == "HoldAndDrain"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func truncate(rows []QueuedWorkload) []QueuedWorkload {
	if len(rows) > maxSchedulingRows {
		return rows[:maxSchedulingRows]
	}
	return rows
}
