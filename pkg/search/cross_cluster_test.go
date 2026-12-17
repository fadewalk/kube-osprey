package search

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/middleware"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/resources"
	"github.com/gin-gonic/gin"
)

type fakeClusterSnapshotter struct {
	clients map[string]*cluster.ClientSet
	errors  map[string]string
}

func (f fakeClusterSnapshotter) SnapshotState() (map[string]*cluster.ClientSet, map[string]string, string) {
	return f.clients, f.errors, ""
}

func crossClusterSearchContext(t *testing.T, target string, user model.User) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
	ctx.Set("user", user)
	return ctx, rec
}

func TestCrossClusterSearchMergesAndTagsClusters(t *testing.T) {
	searchFuncs := map[string]resources.SearchFunc{
		string(common.Pods): func(c *gin.Context, _ string, _ int64) ([]common.SearchResult, error) {
			cs := c.MustGet("cluster").(*cluster.ClientSet)
			ctxCluster := c.GetString(middleware.ClusterNameKey)
			if cs.Name != ctxCluster {
				return nil, fmt.Errorf("cluster context mismatch: %s != %s", cs.Name, ctxCluster)
			}
			return []common.SearchResult{{Name: "pod-" + cs.Name, ResourceType: string(common.Pods)}}, nil
		},
	}
	handler := NewSearchHandler(searchFuncs)
	handler.SetClusterSnapshotter(fakeClusterSnapshotter{
		clients: map[string]*cluster.ClientSet{
			"cluster-a": {Name: "cluster-a"},
			"cluster-b": {Name: "cluster-b"},
		},
		errors: map[string]string{"cluster-c": "waiting for cluster agent connection"},
	})

	ctx, rec := crossClusterSearchContext(t, "/search/cross-cluster?q=pods+pod&limit=10", model.AnonymousUser)
	handler.CrossClusterSearch(ctx)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp CrossClusterSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Total != 2 || len(resp.Results) != 2 {
		t.Fatalf("results = %+v", resp.Results)
	}
	clusters := map[string]string{}
	for _, r := range resp.Results {
		clusters[r.Name] = r.Cluster
	}
	if clusters["pod-cluster-a"] != "cluster-a" || clusters["pod-cluster-b"] != "cluster-b" {
		t.Fatalf("results were not tagged with source cluster: %+v", resp.Results)
	}
	if len(resp.Clusters) != 3 {
		t.Fatalf("cluster statuses = %+v", resp.Clusters)
	}
	if resp.Clusters[2].Name != "cluster-c" || resp.Clusters[2].Error == "" {
		t.Fatalf("error cluster status = %+v", resp.Clusters[2])
	}
}

func TestCrossClusterSearchSkipsInaccessibleClusters(t *testing.T) {
	searchFuncs := map[string]resources.SearchFunc{
		string(common.Pods): func(c *gin.Context, _ string, _ int64) ([]common.SearchResult, error) {
			cs := c.MustGet("cluster").(*cluster.ClientSet)
			return []common.SearchResult{{Name: "pod-" + cs.Name, ResourceType: string(common.Pods)}}, nil
		},
	}
	handler := NewSearchHandler(searchFuncs)
	handler.SetClusterSnapshotter(fakeClusterSnapshotter{
		clients: map[string]*cluster.ClientSet{
			"cluster-a": {Name: "cluster-a"},
			"cluster-b": {Name: "cluster-b"},
		},
	})
	user := model.User{Username: "alice", Roles: []common.Role{{
		Name:       "pod-reader",
		Clusters:   []string{"cluster-a"},
		Namespaces: []string{common.AllNamespaces},
		Resources:  []string{string(common.Pods)},
		Verbs:      []string{string(common.VerbGet)},
	}}}

	ctx, rec := crossClusterSearchContext(t, "/search/cross-cluster?q=pods+pod&limit=10", user)
	handler.CrossClusterSearch(ctx)

	var resp CrossClusterSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Clusters) != 1 || resp.Clusters[0].Name != "cluster-a" {
		t.Fatalf("inaccessible cluster leaked into statuses: %+v", resp.Clusters)
	}
	for _, r := range resp.Results {
		if r.Cluster != "cluster-a" {
			t.Fatalf("inaccessible cluster result returned: %+v", r)
		}
	}
}

func TestCrossClusterSearchRespectsLimit(t *testing.T) {
	searchFuncs := map[string]resources.SearchFunc{
		"pods": func(c *gin.Context, _ string, _ int64) ([]common.SearchResult, error) {
			cs := c.MustGet("cluster").(*cluster.ClientSet)
			return []common.SearchResult{{Name: "nginx-" + cs.Name, ResourceType: "pods"}}, nil
		},
	}
	handler := NewSearchHandler(searchFuncs)
	handler.SetClusterSnapshotter(fakeClusterSnapshotter{
		clients: map[string]*cluster.ClientSet{
			"cluster-a": {Name: "cluster-a"},
			"cluster-b": {Name: "cluster-b"},
		},
	})

	ctx, rec := crossClusterSearchContext(t, "/search/cross-cluster?q=pods+nginx&limit=1", model.AnonymousUser)
	handler.CrossClusterSearch(ctx)

	var resp CrossClusterSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Total != 1 || len(resp.Results) != 1 {
		t.Fatalf("limit not applied: total=%d results=%+v", resp.Total, resp.Results)
	}
}
