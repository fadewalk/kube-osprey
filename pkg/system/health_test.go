package system

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// runHealthReport executes GetHealthReport against a fake cluster populated
// with objects and decodes the response. Each invocation builds its own client
// so concurrent callers never share mutable test fixtures.
func runHealthReport(objects []client.Object) (HealthReport, error) {
	gin.SetMode(gin.TestMode)
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		corev1.AddToScheme,
		appsv1.AddToScheme,
		discoveryv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			return HealthReport{}, err
		}
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
	clientSet := &cluster.ClientSet{
		Name:      "prod",
		K8sClient: &kube.K8sClient{Client: fakeClient},
	}
	user := model.User{Username: "alice", Roles: []common.Role{{
		Name:     "prod-viewer",
		Clusters: []string{"prod"},
	}}}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/system/health", nil)
	ctx.Set("cluster", clientSet)
	ctx.Set("user", user)

	GetHealthReport(ctx)

	var report HealthReport
	if recorder.Code != http.StatusOK {
		return report, fmt.Errorf("status = %d, body: %s", recorder.Code, recorder.Body.String())
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &report); err != nil {
		return report, err
	}
	return report, nil
}

func findCheck(report HealthReport, id string) *HealthCheck {
	for i := range report.Checks {
		if report.Checks[i].ID == id {
			return &report.Checks[i]
		}
	}
	return nil
}

func checkIDs(report HealthReport) []string {
	ids := make([]string, 0, len(report.Checks))
	for _, check := range report.Checks {
		ids = append(ids, check.ID)
	}
	return ids
}

func notReadyNode(name string) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
			{Type: corev1.NodeReady, Status: corev1.ConditionFalse},
		}},
	}
}

func readyNode(name string) *corev1.Node { //nolint:unparam // fixture helper mirrors notReadyNode
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
			{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
		}},
	}
}

func runningPod(name string, statuses []corev1.ContainerStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", CreationTimestamp: metav1.Now()},
		Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			ContainerStatuses: statuses,
		},
	}
}

func oomTerminated() *corev1.ContainerStateTerminated {
	return &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}
}

// TestGetHealthReportConcurrentDeterministic runs the handler from many
// goroutines at once: the race detector guards against data races while the
// per-run comparison pins the merged check order.
func TestGetHealthReportConcurrentDeterministic(t *testing.T) {
	expectedIDs := []string{
		"node_not_ready",
		"pod_crashloop",
		"pod_oom_killed",
		"pvc_pending",
		"service_no_endpoints",
		"workload_degraded",
		"prometheus_not_configured",
	}
	objects := func() []client.Object {
		crashOOM := runningPod("crash-oom", []corev1.ContainerStatus{{
			State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
			LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
			RestartCount:         5,
		}})
		oomRestart := runningPod("oom-restart", []corev1.ContainerStatus{{
			State:                corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
			LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
			RestartCount:         2,
		}})
		return []client.Object{
			notReadyNode("node-a"),
			crashOOM,
			oomRestart,
			&corev1.PersistentVolumeClaim{
				ObjectMeta: metav1.ObjectMeta{Name: "stuck", Namespace: "default"},
				Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending},
			},
			&corev1.Service{
				ObjectMeta: metav1.ObjectMeta{Name: "lonely", Namespace: "default"},
				Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "lonely"}},
			},
			deployment("api", 3, 1),
		}
	}

	const runs = 32
	results := make([][]string, runs)
	errs := make([]error, runs)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			report, err := runHealthReport(objects())
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = checkIDs(report)
		}(i)
	}
	wg.Wait()

	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("run %d failed: %v", i, errs[i])
		}
	}
	for i := range results {
		if !slices.Equal(results[i], expectedIDs) {
			t.Fatalf("run %d check order = %v, want %v", i, results[i], expectedIDs)
		}
	}

	report, err := runHealthReport(objects())
	if err != nil {
		t.Fatalf("sequential run failed: %v", err)
	}
	// 3 critical (-15 each) + 3 warning (-5 each); the info check is free.
	if report.Score != 40 {
		t.Fatalf("score = %d, want 40", report.Score)
	}
}

func TestGetHealthReportOOMKilled(t *testing.T) {
	stableOldOOM := runningPod("oom-stable", []corev1.ContainerStatus{{
		State:                corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
		LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
	}})
	failedOOM := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "oom-failed", Namespace: "default", CreationTimestamp: metav1.Now()},
		Status: corev1.PodStatus{
			Phase: corev1.PodFailed,
			ContainerStatuses: []corev1.ContainerStatus{{
				State:        corev1.ContainerState{Terminated: oomTerminated()},
				RestartCount: 0,
			}},
		},
	}
	initOOM := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "oom-init", Namespace: "default", CreationTimestamp: metav1.Now()},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			InitContainerStatuses: []corev1.ContainerStatus{{
				State:                corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
				LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
				RestartCount:         3,
			}},
		},
	}
	crashOOM := runningPod("crash-oom", []corev1.ContainerStatus{{
		State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
		LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
		RestartCount:         5,
	}})
	oomRestart := runningPod("oom-restart", []corev1.ContainerStatus{{
		State:                corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
		LastTerminationState: corev1.ContainerState{Terminated: oomTerminated()},
		RestartCount:         2,
	}})

	report, err := runHealthReport([]client.Object{
		readyNode("node-a"),
		oomRestart,   // counted: RestartCount > 0 with OOM last termination
		stableOldOOM, // ignored: stably running, never restarted
		failedOOM,    // counted: terminal pod failed because of OOM
		initOOM,      // counted: init container OOM restart
		crashOOM,     // crashloop only, must not double-count as OOM
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	oom := findCheck(report, "pod_oom_killed")
	if oom == nil {
		t.Fatalf("pod_oom_killed check missing from %v", checkIDs(report))
	}
	if oom.Count != 3 {
		t.Fatalf("pod_oom_killed count = %d, want 3", oom.Count)
	}
	if oom.Category != "workloads" || oom.Severity != "critical" || oom.Sample == "" {
		t.Fatalf("pod_oom_killed metadata = %+v", *oom)
	}
	crash := findCheck(report, "pod_crashloop")
	if crash == nil || crash.Count != 1 {
		t.Fatalf("pod_crashloop = %+v, want count 1", crash)
	}
}

func TestGetHealthReportServiceNoEndpoints(t *testing.T) {
	ready := true
	notReady := false
	objects := []client.Object{
		// Positive: has a ready endpoint address.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "ready-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "web"}},
		},
		&corev1.Endpoints{
			ObjectMeta: metav1.ObjectMeta{Name: "ready-svc", Namespace: "default"},
			Subsets: []corev1.EndpointSubset{{
				Addresses: []corev1.EndpointAddress{{IP: "10.0.0.1"}},
			}},
		},
		// Positive: endpoints exist but no ready address.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "empty-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "api"}},
		},
		&corev1.Endpoints{
			ObjectMeta: metav1.ObjectMeta{Name: "empty-svc", Namespace: "default"},
			Subsets: []corev1.EndpointSubset{{
				NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.0.0.2"}},
			}},
		},
		// Positive: no Endpoints object and no EndpointSlices at all.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "missing-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "worker"}},
		},
		// Negative: ExternalName services have no managed endpoints.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "external-svc", Namespace: "default"},
			Spec: corev1.ServiceSpec{
				Type:         corev1.ServiceTypeExternalName,
				ExternalName: "example.com",
			},
		},
		// Negative: selector-less services manage endpoints externally.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "static-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{ClusterIP: "None"},
		},
		// Negative: no legacy Endpoints, but a ready EndpointSlice exists.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "sliced-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "mesh"}},
		},
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "sliced-svc-abc",
				Namespace: "default",
				Labels:    map[string]string{discoveryv1.LabelServiceName: "sliced-svc"},
			},
			AddressType: discoveryv1.AddressTypeIPv4,
			Endpoints: []discoveryv1.Endpoint{{
				Addresses:  []string{"10.0.0.5"},
				Conditions: discoveryv1.EndpointConditions{Ready: &ready},
			}},
		},
		// Positive: EndpointSlice exists but reports not ready.
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "sliced-down-svc", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "down"}},
		},
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "sliced-down-svc-abc",
				Namespace: "default",
				Labels:    map[string]string{discoveryv1.LabelServiceName: "sliced-down-svc"},
			},
			AddressType: discoveryv1.AddressTypeIPv4,
			Endpoints: []discoveryv1.Endpoint{{
				Addresses:  []string{"10.0.0.6"},
				Conditions: discoveryv1.EndpointConditions{Ready: &notReady},
			}},
		},
	}

	report, err := runHealthReport(objects)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	check := findCheck(report, "service_no_endpoints")
	if check == nil {
		t.Fatalf("service_no_endpoints check missing from %v", checkIDs(report))
	}
	if check.Count != 3 {
		t.Fatalf("service_no_endpoints count = %d, want 3 (empty-svc, missing-svc, sliced-down-svc)", check.Count)
	}
	if check.Category != "workloads" || check.Severity != "warning" || check.Sample == "" {
		t.Fatalf("service_no_endpoints metadata = %+v", *check)
	}
}

func TestGetHealthReportWorkloadDegraded(t *testing.T) {
	report, err := runHealthReport([]client.Object{
		readyNode("node-a"),
		deployment("deployment-short", 3, 1),
		deployment("deployment-fine", 3, 3),
		deployment("deployment-zero", 0, 0),
		statefulSet("sts-short", 2, 0),
		statefulSet("sts-fine", 1, 1),
		daemonSet("ds-short", 3, 1),
		daemonSet("ds-fine", 3, 3),
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	check := findCheck(report, "workload_degraded")
	if check == nil {
		t.Fatalf("workload_degraded check missing from %v", checkIDs(report))
	}
	if check.Count != 3 {
		t.Fatalf("workload_degraded count = %d, want 3 (deployment-short, sts-short, ds-short)", check.Count)
	}
	if check.Category != "workloads" || check.Severity != "warning" || check.Sample == "" {
		t.Fatalf("workload_degraded metadata = %+v", *check)
	}

	// A deployment with nil replicas is treated as defaulted/unknown, never flagged.
	report, err = runHealthReport([]client.Object{
		readyNode("node-a"),
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "nil-replicas", Namespace: "default"},
			Spec:       appsv1.DeploymentSpec{Replicas: nil},
		},
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if check := findCheck(report, "workload_degraded"); check != nil {
		t.Fatalf("workload_degraded = %+v, want absent for nil replicas", *check)
	}
}

func TestGetHealthReportHealthyClusterScores100(t *testing.T) {
	report, err := runHealthReport([]client.Object{
		readyNode("node-a"),
		runningPod("healthy", []corev1.ContainerStatus{{
			State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
			Ready: true,
		}}),
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "web"}},
		},
		&corev1.Endpoints{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Subsets: []corev1.EndpointSubset{{
				Addresses: []corev1.EndpointAddress{{IP: "10.0.0.1"}},
			}},
		},
		deployment("api", 2, 2),
	})
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if report.Score != 100 {
		t.Fatalf("score = %d, want 100", report.Score)
	}
	if report.PrometheusEnabled {
		t.Fatalf("prometheusEnabled = true, want false for nil prom client")
	}
	for _, check := range report.Checks {
		if check.Severity == "critical" || check.Severity == "warning" {
			t.Fatalf("unexpected failing check on healthy cluster: %+v", check)
		}
	}
	if ids := checkIDs(report); !slices.Equal(ids, []string{"prometheus_not_configured"}) {
		t.Fatalf("checks = %v, want only prometheus_not_configured", ids)
	}
}

func deployment(name string, desired, ready int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &desired,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
		},
		Status: appsv1.DeploymentStatus{ReadyReplicas: ready},
	}
}

func statefulSet(name string, desired, ready int32) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: appsv1.StatefulSetSpec{
			Replicas: &desired,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
		},
		Status: appsv1.StatefulSetStatus{ReadyReplicas: ready},
	}
}

func daemonSet(name string, desired, available int32) *appsv1.DaemonSet {
	return &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: appsv1.DaemonSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": name}},
		},
		Status: appsv1.DaemonSetStatus{
			DesiredNumberScheduled: desired,
			NumberAvailable:        available,
			NumberUnavailable:      desired - available,
		},
	}
}
