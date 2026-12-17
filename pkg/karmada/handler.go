package karmada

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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Karmada is a multi-cluster orchestration control plane. KubeOsprey never
// schedules, propagates or fails over anything here; it only reads the control
// plane's own objects so operators can see what Karmada decided.
const (
	clusterAPIGroup = "cluster.karmada.io"
	workAPIGroup    = "work.karmada.io"

	maxBindings = 200
	maxWorks    = 200
)

type Handler struct{}

func NewHandler() *Handler {
	return &Handler{}
}

// Report is the read-only snapshot rendered by the Karmada page and plugin.
type Report struct {
	Available         bool          `json:"available"`
	Version           string        `json:"version,omitempty"`
	Summary           Summary       `json:"summary"`
	Clusters          []ClusterInfo `json:"clusters"`
	Bindings          []BindingInfo `json:"bindings"`
	Works             []WorkInfo    `json:"works"`
	BindingsTruncated bool          `json:"bindingsTruncated,omitempty"`
	WorksTruncated    bool          `json:"worksTruncated,omitempty"`
	Notes             []string      `json:"notes,omitempty"`
}

type Summary struct {
	Clusters          int `json:"clusters"`
	ReadyClusters     int `json:"readyClusters"`
	Bindings          int `json:"bindings"`
	UnappliedBindings int `json:"unappliedBindings"`
	Works             int `json:"works"`
}

type Condition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime,omitempty"`
}

type Taint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

type ClusterInfo struct {
	Name               string  `json:"name"`
	SyncMode           string  `json:"syncMode,omitempty"`
	KubernetesVersion  string  `json:"kubernetesVersion,omitempty"`
	Ready              string  `json:"ready"`
	ReadyReason        string  `json:"readyReason,omitempty"`
	ReadyMessage       string  `json:"readyMessage,omitempty"`
	LastTransitionTime string  `json:"lastTransitionTime,omitempty"`
	TotalNodes         int64   `json:"totalNodes"`
	ReadyNodes         int64   `json:"readyNodes"`
	Taints             []Taint `json:"taints,omitempty"`
	Age                string  `json:"age,omitempty"`
}

type BindingCluster struct {
	Cluster        string `json:"cluster"`
	Applied        bool   `json:"applied"`
	AppliedMessage string `json:"appliedMessage,omitempty"`
}

type BindingInfo struct {
	Kind               string           `json:"kind"`
	Namespace          string           `json:"namespace,omitempty"`
	Name               string           `json:"name"`
	ResourceAPIVersion string           `json:"resourceApiVersion,omitempty"`
	ResourceKind       string           `json:"resourceKind"`
	ResourceName       string           `json:"resourceName"`
	ResourceNamespace  string           `json:"resourceNamespace,omitempty"`
	Scheduled          bool             `json:"scheduled"`
	FullyApplied       bool             `json:"fullyApplied"`
	State              string           `json:"state"`
	StateMessage       string           `json:"stateMessage,omitempty"`
	Clusters           []BindingCluster `json:"clusters"`
	Age                string           `json:"age,omitempty"`
}

type WorkInfo struct {
	Namespace        string `json:"namespace"`
	Name             string `json:"name"`
	BindingName      string `json:"bindingName,omitempty"`
	BindingNamespace string `json:"bindingNamespace,omitempty"`
	Manifests        int    `json:"manifests"`
	Applied          bool   `json:"applied"`
	Available        bool   `json:"available"`
	Message          string `json:"message,omitempty"`
	Age              string `json:"age,omitempty"`
}

// GetOverview reads Karmada's cluster-scoped control plane objects from the
// selected cluster. A cluster without Karmada returns available=false and a
// note instead of an error, because most clusters do not run Karmada.
func (h *Handler) GetOverview(c *gin.Context) {
	cs := c.MustGet("cluster").(*cluster.ClientSet)
	user := c.MustGet("user").(model.User)
	if !rbac.CanAccessCluster(user, cs.Name) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, Collect(ctx, cs))
}

func Collect(ctx context.Context, cs *cluster.ClientSet) Report {
	report := Report{
		Clusters: []ClusterInfo{},
		Bindings: []BindingInfo{},
		Works:    []WorkInfo{},
	}
	if cs == nil || cs.K8sClient == nil || cs.K8sClient.ClientSet == nil {
		report.Notes = append(report.Notes, "cluster client unavailable")
		return report
	}
	if cs.DynamicClient == nil {
		report.Notes = append(report.Notes, "dynamic client unavailable")
		return report
	}

	clusterResources := discoverGroup(cs, clusterAPIGroup)
	clusterGVR, ok := clusterResources["Cluster"]
	if !ok {
		report.Notes = append(report.Notes, "Karmada is not installed in this cluster (cluster.karmada.io Cluster not found)")
		return report
	}
	report.Available = true
	report.Version = clusterGVR.GroupVersion().String()

	clusterList, err := cs.DynamicClient.Resource(clusterGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		report.Notes = append(report.Notes, "clusters: "+err.Error())
	} else {
		for i := range clusterList.Items {
			report.Clusters = append(report.Clusters, parseCluster(&clusterList.Items[i]))
		}
		sortClusters(report.Clusters)
		report.Summary.Clusters = len(report.Clusters)
		for i := range report.Clusters {
			if report.Clusters[i].Ready == "True" {
				report.Summary.ReadyClusters++
			}
		}
	}

	workResources := discoverGroup(cs, workAPIGroup)
	bindings := make([]BindingInfo, 0)

	if gvr, found := workResources["ResourceBinding"]; found {
		list, err := cs.DynamicClient.Resource(gvr).Namespace(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
		if err != nil {
			report.Notes = append(report.Notes, "resourcebindings: "+err.Error())
		} else {
			for i := range list.Items {
				bindings = append(bindings, parseBinding(&list.Items[i], "ResourceBinding"))
			}
		}
	}
	if gvr, found := workResources["ClusterResourceBinding"]; found {
		list, err := cs.DynamicClient.Resource(gvr).List(ctx, metav1.ListOptions{})
		if err != nil {
			report.Notes = append(report.Notes, "clusterresourcebindings: "+err.Error())
		} else {
			for i := range list.Items {
				bindings = append(bindings, parseBinding(&list.Items[i], "ClusterResourceBinding"))
			}
		}
	}
	sortBindings(bindings)
	report.Summary.Bindings = len(bindings)
	for i := range bindings {
		if bindings[i].State != "Applied" {
			report.Summary.UnappliedBindings++
		}
	}
	if len(bindings) > maxBindings {
		bindings = bindings[:maxBindings]
		report.BindingsTruncated = true
	}
	report.Bindings = bindings

	works := make([]WorkInfo, 0)
	if gvr, found := workResources["Work"]; found {
		list, err := cs.DynamicClient.Resource(gvr).Namespace(metav1.NamespaceAll).List(ctx, metav1.ListOptions{})
		if err != nil {
			report.Notes = append(report.Notes, "works: "+err.Error())
		} else {
			for i := range list.Items {
				works = append(works, parseWork(&list.Items[i]))
			}
		}
	}
	sortWorks(works)
	report.Summary.Works = len(works)
	if len(works) > maxWorks {
		works = works[:maxWorks]
		report.WorksTruncated = true
	}
	report.Works = works

	return report
}

// discoverGroup returns the resource name for every kind served by a group,
// preferring the first version discovery advertises so clusters on a newer
// Karmada API version are read as that version instead of a hard-coded one.
func discoverGroup(cs *cluster.ClientSet, group string) map[string]schema.GroupVersionResource {
	out := map[string]schema.GroupVersionResource{}
	groups, err := cs.K8sClient.ClientSet.Discovery().ServerGroups()
	if err != nil {
		return out
	}
	for i := range groups.Groups {
		g := &groups.Groups[i]
		if g.Name != group {
			continue
		}
		for _, v := range g.Versions {
			list, err := cs.K8sClient.ClientSet.Discovery().ServerResourcesForGroupVersion(v.GroupVersion)
			if err != nil {
				continue
			}
			for j := range list.APIResources {
				res := &list.APIResources[j]
				if strings.Contains(res.Name, "/") {
					continue
				}
				if _, exists := out[res.Kind]; !exists {
					out[res.Kind] = schema.GroupVersionResource{
						Group:    group,
						Version:  v.Version,
						Resource: res.Name,
					}
				}
			}
		}
		break
	}
	return out
}

func parseCluster(item *unstructured.Unstructured) ClusterInfo {
	info := ClusterInfo{
		Name:              item.GetName(),
		SyncMode:          stringField(item.Object, "spec", "syncMode"),
		KubernetesVersion: stringField(item.Object, "status", "kubernetesVersion"),
		TotalNodes:        intField(item.Object, "status", "nodeSummary", "totalNum"),
		ReadyNodes:        intField(item.Object, "status", "nodeSummary", "readyNum"),
		Ready:             "Unknown",
		Age:               ageOf(item.GetCreationTimestamp().Time),
	}
	if ready := findCondition(conditionsFrom(item.Object, "status", "conditions"), "Ready"); ready != nil {
		info.Ready = ready.Status
		info.ReadyReason = ready.Reason
		info.ReadyMessage = ready.Message
		info.LastTransitionTime = ready.LastTransitionTime
	}
	for _, raw := range sliceField(item.Object, "spec", "taints") {
		taint, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		info.Taints = append(info.Taints, Taint{
			Key:    stringField(taint, "key"),
			Value:  stringField(taint, "value"),
			Effect: stringField(taint, "effect"),
		})
	}
	return info
}

func parseBinding(item *unstructured.Unstructured, kind string) BindingInfo {
	info := BindingInfo{
		Kind:               kind,
		Namespace:          item.GetNamespace(),
		Name:               item.GetName(),
		ResourceAPIVersion: stringField(item.Object, "spec", "resource", "apiVersion"),
		ResourceKind:       stringField(item.Object, "spec", "resource", "kind"),
		ResourceName:       stringField(item.Object, "spec", "resource", "name"),
		ResourceNamespace:  stringField(item.Object, "spec", "resource", "namespace"),
		Scheduled:          true,
		Age:                ageOf(item.GetCreationTimestamp().Time),
		Clusters:           make([]BindingCluster, 0),
	}

	var targets []string
	seen := map[string]bool{}
	addTarget := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		targets = append(targets, name)
	}
	for _, raw := range sliceField(item.Object, "spec", "clusters") {
		if target, ok := raw.(map[string]interface{}); ok {
			addTarget(stringField(target, "name"))
		}
	}
	// Older v1alpha1 bindings carried clusterNames instead of clusters.
	for _, raw := range sliceField(item.Object, "spec", "clusterNames") {
		if name, ok := raw.(string); ok {
			addTarget(name)
		}
	}

	statuses := map[string]BindingCluster{}
	for _, raw := range sliceField(item.Object, "status", "aggregatedStatus") {
		entry, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		name := stringField(entry, "clusterName")
		if name == "" {
			continue
		}
		applied, _, _ := unstructured.NestedBool(entry, "applied")
		statuses[name] = BindingCluster{
			Cluster:        name,
			Applied:        applied,
			AppliedMessage: stringField(entry, "appliedMessage"),
		}
		addTarget(name)
	}
	for _, name := range targets {
		status, ok := statuses[name]
		if !ok {
			status = BindingCluster{Cluster: name}
		}
		info.Clusters = append(info.Clusters, status)
	}

	conditions := conditionsFrom(item.Object, "status", "conditions")
	if scheduled := findCondition(conditions, "Scheduled"); scheduled != nil {
		info.Scheduled = scheduled.Status == "True"
		if !info.Scheduled {
			info.StateMessage = firstNonEmpty(scheduled.Message, scheduled.Reason)
		}
	}
	fullyApplied := findCondition(conditions, "FullyApplied")
	if fullyApplied != nil {
		info.FullyApplied = fullyApplied.Status == "True"
		if !info.FullyApplied && info.StateMessage == "" {
			info.StateMessage = firstNonEmpty(fullyApplied.Message, fullyApplied.Reason)
		}
	} else if info.Scheduled && len(info.Clusters) > 0 {
		allApplied := true
		for i := range info.Clusters {
			if !info.Clusters[i].Applied {
				allApplied = false
				break
			}
		}
		info.FullyApplied = allApplied
	}

	switch {
	case !info.Scheduled:
		info.State = "Pending"
	case info.FullyApplied:
		info.State = "Applied"
	case fullyApplied != nil && strings.Contains(strings.ToLower(fullyApplied.Reason), "fail"):
		info.State = "Failed"
	default:
		info.State = "Applying"
	}
	return info
}

func parseWork(item *unstructured.Unstructured) WorkInfo {
	labels := item.GetLabels()
	info := WorkInfo{
		Namespace:        item.GetNamespace(),
		Name:             item.GetName(),
		BindingName:      labels["resourcebinding.karmada.io/name"],
		BindingNamespace: labels["resourcebinding.karmada.io/namespace"],
		Manifests:        len(sliceField(item.Object, "spec", "manifests")),
		Age:              ageOf(item.GetCreationTimestamp().Time),
	}
	conditions := conditionsFrom(item.Object, "status", "conditions")
	if applied := findCondition(conditions, "Applied"); applied != nil {
		info.Applied = applied.Status == "True"
		if !info.Applied {
			info.Message = firstNonEmpty(applied.Message, applied.Reason)
		}
	}
	if available := findCondition(conditions, "Available"); available != nil {
		info.Available = available.Status == "True"
		if !info.Available && info.Message == "" {
			info.Message = firstNonEmpty(available.Message, available.Reason)
		}
	}
	return info
}

func conditionsFrom(obj map[string]interface{}, fields ...string) []Condition {
	var out []Condition
	for _, raw := range sliceField(obj, fields...) {
		entry, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		cond := Condition{
			Type:               stringField(entry, "type"),
			Status:             stringField(entry, "status"),
			Reason:             stringField(entry, "reason"),
			Message:            stringField(entry, "message"),
			LastTransitionTime: stringField(entry, "lastTransitionTime"),
		}
		if cond.Type != "" {
			out = append(out, cond)
		}
	}
	return out
}

func findCondition(conditions []Condition, conditionType string) *Condition {
	for i := range conditions {
		if conditions[i].Type == conditionType {
			return &conditions[i]
		}
	}
	return nil
}

func sortClusters(clusters []ClusterInfo) {
	sort.SliceStable(clusters, func(i, j int) bool {
		if clusters[i].Ready != clusters[j].Ready {
			return readySeverity(clusters[i].Ready) < readySeverity(clusters[j].Ready)
		}
		return clusters[i].Name < clusters[j].Name
	})
}

func readySeverity(ready string) int {
	switch ready {
	case "False":
		return 0
	case "Unknown":
		return 1
	default:
		return 2
	}
}

func sortBindings(bindings []BindingInfo) {
	sort.SliceStable(bindings, func(i, j int) bool {
		left, right := bindings[i], bindings[j]
		if stateSeverity(left.State) != stateSeverity(right.State) {
			return stateSeverity(left.State) < stateSeverity(right.State)
		}
		if left.Namespace != right.Namespace {
			return left.Namespace < right.Namespace
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		return left.Kind < right.Kind
	})
}

func stateSeverity(state string) int {
	switch state {
	case "Pending":
		return 0
	case "Failed":
		return 1
	case "Applying":
		return 2
	default:
		return 3
	}
}

func sortWorks(works []WorkInfo) {
	sort.SliceStable(works, func(i, j int) bool {
		left, right := works[i], works[j]
		if left.Applied != right.Applied {
			return !left.Applied
		}
		if left.Available != right.Available {
			return !left.Available
		}
		if left.Namespace != right.Namespace {
			return left.Namespace < right.Namespace
		}
		return left.Name < right.Name
	})
}

func stringField(obj map[string]interface{}, fields ...string) string {
	value, _, _ := unstructured.NestedString(obj, fields...)
	return value
}

func sliceField(obj map[string]interface{}, fields ...string) []interface{} {
	value, _, _ := unstructured.NestedSlice(obj, fields...)
	return value
}

func intField(obj map[string]interface{}, fields ...string) int64 {
	value, found, _ := unstructured.NestedFieldNoCopy(obj, fields...)
	if !found || value == nil {
		return 0
	}
	switch v := value.(type) {
	case int64:
		return v
	case int32:
		return int64(v)
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func ageOf(created time.Time) string {
	if created.IsZero() {
		return ""
	}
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

func plural(n int, unit string) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n) + unit
}
