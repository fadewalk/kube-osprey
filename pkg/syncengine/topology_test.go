package syncengine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

func topologyTestUser(namespaces ...string) model.User {
	return model.User{
		Username: "alice",
		Provider: "password",
		Roles: []common.Role{{
			Name:       "topology-reader",
			Clusters:   []string{"c1"},
			Resources:  []string{"pods"},
			Namespaces: namespaces,
			Verbs:      []string{"get"},
		}},
	}
}

func performTopology(t *testing.T, user any, namespace string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	query := ""
	if namespace != "" {
		query = "?namespace=" + namespace
	}
	c.Request = httptest.NewRequest(http.MethodGet, "/topology"+query, nil)
	if user != nil {
		c.Set("user", user)
	}
	c.Set("cluster", &cluster.ClientSet{Name: "c1"})
	HandleTopology(c)
	return w
}

func TestTopologyRBACNamespaceScoping(t *testing.T) {
	setupSyncDB(t)
	if err := upsertObjects([]*model.SyncObject{row("c1", "u1", "web", "default", "1")}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	nsUser := topologyTestUser("default")
	allUser := topologyTestUser("*")

	cases := []struct {
		name     string
		user     model.User
		query    string
		wantCode int
	}{
		{"ns user own namespace", nsUser, "default", http.StatusOK},
		{"ns user other namespace", nsUser, "kube-system", http.StatusForbidden},
		{"ns user all namespaces", nsUser, "_all", http.StatusForbidden},
		{"ns user default view", nsUser, "", http.StatusForbidden},
		{"cluster user all namespaces", allUser, "", http.StatusOK},
		{"cluster user _all", allUser, "_all", http.StatusOK},
		{"cluster user specific namespace", allUser, "default", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := performTopology(t, tc.user, tc.query)
			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d, body: %s", w.Code, tc.wantCode, w.Body.String())
			}
		})
	}

	// Missing user context is rejected before any data access.
	if w := performTopology(t, nil, "default"); w.Code != http.StatusUnauthorized {
		t.Fatalf("no user: status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestTopologyObjectsTruncation(t *testing.T) {
	setupSyncDB(t)

	// Below the cap: no truncation flag.
	seedTopologyRows(t, 3)
	rows, truncated, err := TopologyObjects("c1", "_all")
	if err != nil {
		t.Fatalf("TopologyObjects: %v", err)
	}
	if len(rows) != 3 || truncated {
		t.Fatalf("below cap: got %d rows, truncated=%v, want 3, false", len(rows), truncated)
	}

	// One row past the cap: exactly topologyLimit rows back and truncated set.
	seedTopologyRows(t, topologyLimit+2)
	rows, truncated, err = TopologyObjects("c1", "_all")
	if err != nil {
		t.Fatalf("TopologyObjects: %v", err)
	}
	if len(rows) != topologyLimit {
		t.Fatalf("above cap: got %d rows, want %d", len(rows), topologyLimit)
	}
	if !truncated {
		t.Fatal("above cap: truncated must be true")
	}
}

func seedTopologyRows(t *testing.T, n int) {
	t.Helper()
	base := time.Now()
	rows := make([]*model.SyncObject, 0, n)
	for i := 0; i < n; i++ {
		r := row("c1", fmt.Sprintf("seed-u%d-%d", n, i), fmt.Sprintf("pod-%d", i), "default", "1")
		r.CreationTimestamp = base.Add(-time.Duration(i) * time.Second)
		rows = append(rows, r)
	}
	if err := model.DB.CreateInBatches(rows, 500).Error; err != nil {
		t.Fatalf("seed rows: %v", err)
	}
}

func podRow(objectJSON string) model.SyncObject {
	return model.SyncObject{
		ClusterName:       "c1",
		UID:               "u-h",
		Kind:              "Pod",
		Resource:          "pods",
		Namespace:         "default",
		Name:              "web",
		CreationTimestamp: time.Now(),
		ObjectJSON:        objectJSON,
	}
}

func TestTopologyNodeHealthPods(t *testing.T) {
	cases := []struct {
		name         string
		objectJSON   string
		wantStatus   string
		wantRestarts int32
		wantReady    string
		wantHealth   string
	}{
		{
			name: "crashloop backoff",
			objectJSON: `{"kind":"Pod","status":{"phase":"Running","containerStatuses":[` +
				`{"ready":false,"restartCount":7,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`,
			wantStatus: "Running", wantRestarts: 7, wantReady: "false", wantHealth: HealthError,
		},
		{
			name: "oomkilled",
			objectJSON: `{"kind":"Pod","status":{"phase":"Running","containerStatuses":[` +
				`{"ready":false,"restartCount":2,"state":{"waiting":{"reason":"CrashLoopBackOff"},"terminated":{"reason":"OOMKilled","exitCode":137}}}]}}`,
			wantStatus: "Running", wantRestarts: 2, wantReady: "false", wantHealth: HealthError,
		},
		{
			name:       "pending",
			objectJSON: `{"kind":"Pod","status":{"phase":"Pending","containerStatuses":[]}}`,
			wantStatus: "Pending",
			wantReady:  "true",
			wantHealth: HealthWarning,
		},
		{
			name: "healthy running",
			objectJSON: `{"kind":"Pod","status":{"phase":"Running","containerStatuses":[` +
				`{"ready":true,"restartCount":1,"state":{"running":{"startedAt":"2026-01-01T00:00:00Z"}}},` +
				`{"ready":true,"restartCount":0,"state":{"running":{"startedAt":"2026-01-01T00:00:00Z"}}}]}}`,
			wantStatus: "Running", wantRestarts: 1, wantReady: "true", wantHealth: HealthHealthy,
		},
		{
			name: "running but container not ready",
			objectJSON: `{"kind":"Pod","status":{"phase":"Running","containerStatuses":[` +
				`{"ready":false,"restartCount":0,"state":{"running":{"startedAt":"2026-01-01T00:00:00Z"}}}]}}`,
			wantStatus: "Running", wantRestarts: 0, wantReady: "false", wantHealth: HealthWarning,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := topologyNode(podRow(tc.objectJSON))
			if node["status"] != tc.wantStatus {
				t.Errorf("status = %v, want %v", node["status"], tc.wantStatus)
			}
			if got := node["restarts"]; got != tc.wantRestarts {
				t.Errorf("restarts = %v, want %v", got, tc.wantRestarts)
			}
			if node["ready"] != tc.wantReady {
				t.Errorf("ready = %v, want %v", node["ready"], tc.wantReady)
			}
			if node["health"] != tc.wantHealth {
				t.Errorf("health = %v, want %v", node["health"], tc.wantHealth)
			}
		})
	}
}

func TestTopologyNodeHealthControllers(t *testing.T) {
	deploymentRow := func(replicas, ready int32) model.SyncObject {
		return model.SyncObject{
			ClusterName:       "c1",
			UID:               "u-dep",
			Kind:              "Deployment",
			Resource:          "deployments",
			Namespace:         "default",
			Name:              "api",
			CreationTimestamp: time.Now(),
			ObjectJSON: fmt.Sprintf(`{"kind":"Deployment","spec":{"replicas":%d},`+
				`"status":{"readyReplicas":%d}}`, replicas, ready),
		}
	}
	cases := []struct {
		name       string
		replicas   int32
		ready      int32
		wantStatus string
		wantReady  string
		wantHealth string
	}{
		{"fully ready", 3, 3, "3/3", "true", HealthHealthy},
		{"partially ready", 3, 2, "2/3", "false", HealthWarning},
		{"none ready", 3, 0, "0/3", "false", HealthError},
		{"scaled to zero", 0, 0, "0/0", "true", HealthHealthy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			node := topologyNode(deploymentRow(tc.replicas, tc.ready))
			if node["status"] != tc.wantStatus {
				t.Errorf("status = %v, want %v", node["status"], tc.wantStatus)
			}
			if node["ready"] != tc.wantReady {
				t.Errorf("ready = %v, want %v", node["ready"], tc.wantReady)
			}
			if node["health"] != tc.wantHealth {
				t.Errorf("health = %v, want %v", node["health"], tc.wantHealth)
			}
		})
	}

	// Resources without health semantics keep the legacy node shape.
	cm := model.SyncObject{
		ClusterName: "c1", UID: "u-cm", Kind: "ConfigMap", Resource: "configmaps",
		Namespace: "default", Name: "cfg", CreationTimestamp: time.Now(),
		ObjectJSON: `{"kind":"ConfigMap","data":{"k":"v"}}`,
	}
	node := topologyNode(cm)
	for _, key := range []string{"status", "restarts", "ready", "health"} {
		if _, ok := node[key]; ok {
			t.Errorf("configmap node must not carry %q metadata", key)
		}
	}
}

func TestTopologyHandlerContract(t *testing.T) {
	setupSyncDB(t)
	crash := podRow(`{"kind":"Pod","metadata":{"name":"crash"},"uid":"u-crash",` +
		`"spec":{"volumes":[{"name":"cfg","configMap":{"name":"app-config"}}]},` +
		`"status":{"phase":"Running","containerStatuses":[` +
		`{"ready":false,"restartCount":9,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`)
	crash.UID, crash.Name = "u-crash", "crash"
	if err := upsertObjects([]*model.SyncObject{&crash}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	w := performTopology(t, topologyTestUser("default"), "default")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Objects   []map[string]any `json:"objects"`
		Edges     []topologyEdge   `json:"edges"`
		Truncated *bool            `json:"truncated"`
		Limit     *int             `json:"limit"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Truncated == nil || *resp.Truncated {
		t.Errorf("truncated = %v, want explicit false", resp.Truncated)
	}
	if resp.Limit == nil || *resp.Limit != topologyLimit {
		t.Errorf("limit = %v, want %d", resp.Limit, topologyLimit)
	}
	if len(resp.Objects) != 2 { // the pod plus its ConfigMap placeholder
		t.Fatalf("objects = %d, want 2 (body: %s)", len(resp.Objects), w.Body.String())
	}
	var node map[string]any
	for _, n := range resp.Objects {
		if n["uid"] == "u-crash" {
			node = n
		}
	}
	if node == nil {
		t.Fatalf("pod node missing (body: %s)", w.Body.String())
	}
	if node["health"] != HealthError || node["restarts"] != float64(9) || node["ready"] != "false" || node["status"] != "Running" {
		t.Errorf("pod node health metadata wrong: %v", node)
	}
	// The referenced ConfigMap becomes a placeholder node without metadata.
	var placeholders int
	for _, n := range resp.Objects {
		if ph, _ := n["placeholder"].(bool); ph {
			placeholders++
			if _, ok := n["health"]; ok {
				t.Error("placeholder node must not carry health metadata")
			}
		}
	}
	if placeholders != 1 {
		t.Fatalf("placeholder nodes = %d, want 1", placeholders)
	}

	// Raw key presence check for the availability flag kept for the UI.
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("raw decode: %v", err)
	}
	if _, ok := raw["available"]; !ok {
		t.Error("response must keep the available key")
	}
}
