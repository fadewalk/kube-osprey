package helm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	repo "helm.sh/helm/v4/pkg/repo/v1"
	"sigs.k8s.io/yaml"
)

// setupHelmTestDB swaps model.DB for a fresh in-memory sqlite database with
// the helm repository table migrated. The previous handle is restored on
// cleanup so tests stay isolated.
func setupHelmTestDB(t *testing.T) {
	t.Helper()
	originalDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.HelmRepository{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
	})
}

func newHelmTestRouter(t *testing.T, handler *HelmChartHandler) *gin.Engine {
	t.Helper()
	originalMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(originalMode) })

	router := gin.New()
	handler.RegisterRoutes(router.Group("/api"))
	handler.RegisterAdminRoutes(router.Group("/admin/api"))
	return router
}

func performHelmRequest(t *testing.T, router *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, reader)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeHelmJSON(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), target); err != nil {
		t.Fatalf("decoding response %q: %v", recorder.Body.String(), err)
	}
}

func resetArtifactHubCache() {
	artifactHubCacheMu.Lock()
	artifactHubCache = map[string]cachedArtifactHubResponse{}
	artifactHubCacheMu.Unlock()
}

// startArtifactHubTestServer points the ArtifactHub API URL vars at a local
// httptest server, resets the response cache, and restores both on cleanup.
func startArtifactHubTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	originalSearchURL := artifactHubSearchURL
	originalPackageAPIURL := artifactHubPackageAPIURL
	originalValuesAPIURL := artifactHubValuesAPIURL
	t.Cleanup(func() {
		artifactHubSearchURL = originalSearchURL
		artifactHubPackageAPIURL = originalPackageAPIURL
		artifactHubValuesAPIURL = originalValuesAPIURL
		resetArtifactHubCache()
	})

	artifactHubSearchURL = server.URL + "/api/v1/packages/search"
	artifactHubPackageAPIURL = server.URL + "/api/v1/packages/helm/"
	artifactHubValuesAPIURL = server.URL + "/api/v1/packages/"
	resetArtifactHubCache()
	return server
}

var (
	helmRepoTestGenerated = time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)
	helmRepoTestCreated   = time.Date(2025, 12, 31, 10, 0, 0, 0, time.UTC)
)

// helmRepoTestServer serves a real chart repository: packaged chart archives
// plus a generated index.yaml, with request counters for cache assertions.
type helmRepoTestServer struct {
	URL            string
	indexFetches   atomic.Int64
	archiveFetches atomic.Int64

	// Optional basic-auth gate; set before issuing the first request.
	authUser     string
	authPassword string

	indexData []byte
	archives  map[string][]byte
}

func startHelmRepoTestServer(t *testing.T, charts ...*chart.Chart) *helmRepoTestServer {
	t.Helper()
	server := &helmRepoTestServer{archives: map[string][]byte{}}
	for _, ch := range charts {
		archivePath, err := chartutil.Save(ch, t.TempDir())
		if err != nil {
			t.Fatalf("packaging test chart %s: %v", ch.Name(), err)
		}
		data, err := os.ReadFile(archivePath)
		if err != nil {
			t.Fatalf("reading packaged chart %s: %v", archivePath, err)
		}
		server.archives[filepath.Base(archivePath)] = data
	}

	httpServer := httptest.NewServer(http.HandlerFunc(server.serveHTTP))
	t.Cleanup(httpServer.Close)
	server.URL = httpServer.URL

	index := repo.NewIndexFile()
	index.Generated = helmRepoTestGenerated
	for _, ch := range charts {
		filename := ch.Name() + "-" + ch.Metadata.Version + ".tgz"
		index.Entries[ch.Name()] = append(index.Entries[ch.Name()], &repo.ChartVersion{
			Metadata: ch.Metadata,
			URLs:     []string{server.URL + "/" + filename},
			Created:  helmRepoTestCreated,
		})
	}
	indexData, err := yaml.Marshal(index)
	if err != nil {
		t.Fatalf("marshaling test index: %v", err)
	}
	server.indexData = indexData
	return server
}

func (s *helmRepoTestServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if s.authUser != "" {
		user, password, ok := r.BasicAuth()
		if !ok || user != s.authUser || password != s.authPassword {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	switch {
	case r.URL.Path == "/index.yaml":
		s.indexFetches.Add(1)
		w.Header().Set("Content-Type", "application/x-yaml")
		_, _ = w.Write(s.indexData)
	case strings.HasSuffix(r.URL.Path, ".tgz"):
		data, ok := s.archives[filepath.Base(r.URL.Path)]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.archiveFetches.Add(1)
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(data)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// startBrokenArchiveRepoServer serves a valid index whose chart archive URL
// points to a missing file, so archive fetches fail while index loads work.
func startBrokenArchiveRepoServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.yaml" {
			index := repo.NewIndexFile()
			index.Generated = helmRepoTestGenerated
			index.Entries["demo"] = repo.ChartVersions{{
				Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "demo", Version: "0.2.0", AppVersion: "1.2.3"},
				URLs:     []string{"http://" + r.Host + "/demo-0.2.0.tgz"},
				Created:  helmRepoTestCreated,
			}}
			data, err := yaml.Marshal(index)
			if err != nil {
				t.Errorf("marshaling index: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/x-yaml")
			_, _ = w.Write(data)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	return server
}

// closedServerURL returns the URL of an already-closed httptest server, used
// to exercise connection failures offline.
func closedServerURL(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	return server.URL
}

func newHelmTestChart(name, version string) *chart.Chart {
	return &chart.Chart{
		Metadata: &chart.Metadata{
			APIVersion:  chart.APIVersionV2,
			Name:        name,
			Version:     version,
			AppVersion:  "1.2.3",
			Description: name + " chart for tests",
			KubeVersion: ">=1.20.0-0",
			Home:        "https://example.com/" + name,
			Icon:        "https://example.com/" + name + ".svg",
			Sources:     []string{"https://github.com/example/" + name},
			Keywords:    []string{"testing", name},
			Maintainers: []*chart.Maintainer{{Name: "tester", Email: "tester@example.com"}},
		},
		Raw: []*common.File{
			{Name: "values.yaml", Data: []byte("replicaCount: 1\n")},
		},
		Files: []*common.File{
			{Name: "README.md", Data: []byte("# " + name + " chart readme\n")},
		},
		Templates: []*common.File{
			{Name: "templates/deployment.yaml", Data: []byte("apiVersion: apps/v1\nkind: Deployment\n")},
		},
	}
}

func createHelmTestRepository(t *testing.T, repository model.HelmRepository) model.HelmRepository {
	t.Helper()
	if err := model.DB.Create(&repository).Error; err != nil {
		t.Fatalf("creating test repository row: %v", err)
	}
	return repository
}
