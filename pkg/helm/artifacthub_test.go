package helm

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const artifactHubSearchBody = `{
	"packages": [
		{
			"name": "nginx",
			"version": "1.2.3",
			"app_version": "1.25.0",
			"description": "NGINX Open Source",
			"logo_image_id": "logo-1",
			"deprecated": false,
			"ts": 1700000000,
			"repository": {"name": "bitnami", "url": "https://charts.bitnami.com/bitnami", "kind": 0}
		},
		{
			"name": "not-helm",
			"version": "2.0.0",
			"ts": 1700000001,
			"repository": {"name": "argoprof", "url": "https://example.com", "kind": 3}
		}
	]
}`

// newArtifactHubSearchRecorder returns a search upstream that records the
// last query it received, counts calls, and replies with a configurable
// status/header/body.
func newArtifactHubSearchRecorder(status int, header map[string]string, body string) (http.HandlerFunc, func() url.Values, func() int64) {
	var mu sync.Mutex
	var lastQuery url.Values
	var calls int64
	return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			calls++
			lastQuery = r.URL.Query()
			mu.Unlock()
			for key, value := range header {
				w.Header().Set(key, value)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}, func() url.Values {
			mu.Lock()
			defer mu.Unlock()
			return lastQuery
		}, func() int64 {
			mu.Lock()
			defer mu.Unlock()
			return calls
		}
}

func TestListArtifactHubChartsDefaultParameters(t *testing.T) {
	handler, lastQuery, _ := newArtifactHubSearchRecorder(http.StatusOK, nil, artifactHubSearchBody)
	startArtifactHubTestServer(t, handler)
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	query := lastQuery()
	require.Equal(t, "0", query.Get("kind"))
	require.Equal(t, "false", query.Get("facets"))
	require.Equal(t, "20", query.Get("limit"))
	require.Equal(t, "0", query.Get("offset"))
	require.Equal(t, "false", query.Get("deprecated"))
	require.Equal(t, "true", query.Get("verified_publisher"))
	require.Equal(t, "stars", query.Get("sort"))
	require.Empty(t, query.Get("ts_query_web"))
}

func TestListArtifactHubChartsParameterClamping(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		wantLimit  string
		wantOffset string
	}{
		{name: "defaults", target: "/api/charts/artifacthub", wantLimit: "20", wantOffset: "0"},
		{name: "zero limit", target: "/api/charts/artifacthub?limit=0", wantLimit: "20", wantOffset: "0"},
		{name: "negative limit", target: "/api/charts/artifacthub?limit=-5", wantLimit: "20", wantOffset: "0"},
		{name: "non numeric limit", target: "/api/charts/artifacthub?limit=abc", wantLimit: "20", wantOffset: "0"},
		{name: "limit above max", target: "/api/charts/artifacthub?limit=61", wantLimit: "60", wantOffset: "0"},
		{name: "limit far above max", target: "/api/charts/artifacthub?limit=1000", wantLimit: "60", wantOffset: "0"},
		{name: "limit within range", target: "/api/charts/artifacthub?limit=45", wantLimit: "45", wantOffset: "0"},
		{name: "negative offset", target: "/api/charts/artifacthub?offset=-3", wantLimit: "20", wantOffset: "0"},
		{name: "non numeric offset", target: "/api/charts/artifacthub?offset=xyz", wantLimit: "20", wantOffset: "0"},
		{name: "offset valid", target: "/api/charts/artifacthub?offset=7", wantLimit: "20", wantOffset: "7"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, lastQuery, _ := newArtifactHubSearchRecorder(http.StatusOK, nil, `{"packages":[]}`)
			startArtifactHubTestServer(t, handler)
			router := newHelmTestRouter(t, NewHelmChartHandler())

			recorder := performHelmRequest(t, router, http.MethodGet, tt.target, "")
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Equal(t, tt.wantLimit, lastQuery().Get("limit"))
			require.Equal(t, tt.wantOffset, lastQuery().Get("offset"))
		})
	}
}

func TestListArtifactHubChartsQueryAndPublisherParams(t *testing.T) {
	tests := []struct {
		name            string
		target          string
		wantQuery       string
		wantSort        string
		wantVerifiedSet bool
	}{
		{
			name:            "query triggers relevance sorting",
			target:          "/api/charts/artifacthub?q=%20%20nginx%20%20",
			wantQuery:       "nginx",
			wantSort:        "relevance",
			wantVerifiedSet: true,
		},
		{
			name:            "blank query keeps stars sorting",
			target:          "/api/charts/artifacthub?q=%20%20",
			wantQuery:       "",
			wantSort:        "stars",
			wantVerifiedSet: true,
		},
		{
			name:            "verified publisher disabled",
			target:          "/api/charts/artifacthub?verifiedPublisher=false",
			wantQuery:       "",
			wantSort:        "stars",
			wantVerifiedSet: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, lastQuery, _ := newArtifactHubSearchRecorder(http.StatusOK, nil, `{"packages":[]}`)
			startArtifactHubTestServer(t, handler)
			router := newHelmTestRouter(t, NewHelmChartHandler())

			recorder := performHelmRequest(t, router, http.MethodGet, tt.target, "")
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

			query := lastQuery()
			require.Equal(t, tt.wantQuery, query.Get("ts_query_web"))
			require.Equal(t, tt.wantSort, query.Get("sort"))
			if tt.wantVerifiedSet {
				require.Equal(t, "true", query.Get("verified_publisher"))
			} else {
				require.Empty(t, query.Get("verified_publisher"))
			}
		})
	}
}

func TestListArtifactHubChartsResponseMapping(t *testing.T) {
	handler, _, _ := newArtifactHubSearchRecorder(http.StatusOK, nil, artifactHubSearchBody)
	startArtifactHubTestServer(t, handler)
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var body struct {
		Items []helmChart `json:"items"`
		Total int         `json:"total"`
	}
	decodeHelmJSON(t, recorder, &body)

	// The kind != 0 package must be filtered out.
	require.Len(t, body.Items, 1)
	require.Equal(t, 1, body.Total)

	item := body.Items[0]
	require.Equal(t, "nginx", item.Name)
	require.Equal(t, "1.2.3", item.Version)
	require.Equal(t, "1.25.0", item.AppVersion)
	require.Equal(t, "NGINX Open Source", item.Description)
	require.Equal(t, "artifacthub", item.Source)
	require.Equal(t, "bitnami", item.RepositoryName)
	require.Equal(t, "https://charts.bitnami.com/bitnami", item.RepositoryURL)
	require.Equal(t, "https://artifacthub.io/image/logo-1", item.Icon)
	require.Equal(t, "https://artifacthub.io/packages/helm/bitnami/nginx", item.ArtifactHubURL)
	require.False(t, item.Deprecated)
	require.NotNil(t, item.UpdatedAt)
	require.True(t, item.UpdatedAt.Equal(time.Unix(1700000000, 0)))
}

func TestListArtifactHubChartsPaginationTotalCount(t *testing.T) {
	tests := []struct {
		name      string
		header    map[string]string
		wantTotal int
	}{
		{name: "missing header falls back to item count", header: nil, wantTotal: 1},
		{name: "invalid header falls back to item count", header: map[string]string{"Pagination-Total-Count": "not-a-number"}, wantTotal: 1},
		{name: "valid header wins", header: map[string]string{"Pagination-Total-Count": "123"}, wantTotal: 123},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, _, _ := newArtifactHubSearchRecorder(http.StatusOK, tt.header, artifactHubSearchBody)
			startArtifactHubTestServer(t, handler)
			router := newHelmTestRouter(t, NewHelmChartHandler())

			recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

			var body struct {
				Items []helmChart `json:"items"`
				Total int         `json:"total"`
			}
			decodeHelmJSON(t, recorder, &body)
			require.Len(t, body.Items, 1)
			require.Equal(t, tt.wantTotal, body.Total)
		})
	}
}

func TestListArtifactHubChartsUpstreamFailures(t *testing.T) {
	t.Run("non 200 status becomes 502", func(t *testing.T) {
		handler, _, _ := newArtifactHubSearchRecorder(http.StatusForbidden, nil, "forbidden")
		startArtifactHubTestServer(t, handler)
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
		require.Contains(t, recorder.Body.String(), "artifact hub request failed")
	})

	t.Run("invalid json becomes 502", func(t *testing.T) {
		handler, _, _ := newArtifactHubSearchRecorder(http.StatusOK, nil, "<html>not json</html>")
		startArtifactHubTestServer(t, handler)
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestListArtifactHubChartsCaching(t *testing.T) {
	handler, _, calls := newArtifactHubSearchRecorder(http.StatusOK, nil, artifactHubSearchBody)
	startArtifactHubTestServer(t, handler)
	router := newHelmTestRouter(t, NewHelmChartHandler())

	for i := 0; i < 3; i++ {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub?limit=20", "")
		require.Equal(t, http.StatusOK, recorder.Code)
	}
	require.Equal(t, int64(1), calls(), "identical requests must reuse the cached response")

	// A different query composes a different upstream URL and misses the cache.
	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub?limit=20&q=nginx", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, int64(2), calls())
}

func TestListArtifactHubChartsCacheExpiry(t *testing.T) {
	handler, _, calls := newArtifactHubSearchRecorder(http.StatusOK, nil, artifactHubSearchBody)
	server := startArtifactHubTestServer(t, handler)
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, int64(1), calls())

	cacheKey := server.URL + "/api/v1/packages/search?" + url.Values{
		"kind": {"0"}, "facets": {"false"}, "limit": {"20"}, "offset": {"0"},
		"deprecated": {"false"}, "verified_publisher": {"true"}, "sort": {"stars"},
	}.Encode()
	artifactHubCacheMu.Lock()
	cached, ok := artifactHubCache[cacheKey]
	require.True(t, ok, "expected a cache entry for the composed search URL")
	cached.expiresAt = time.Now().Add(-time.Second)
	artifactHubCache[cacheKey] = cached
	artifactHubCacheMu.Unlock()

	recorder = performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub", "")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, int64(2), calls(), "an expired cache entry must trigger a refetch")
}

const artifactHubDetailBody = `{
	"package_id": "pkg-1",
	"name": "nginx",
	"version": "1.2.3",
	"app_version": "1.25.0",
	"description": "NGINX Open Source",
	"logo_image_id": "logo-1",
	"deprecated": false,
	"ts": 1700000000,
	"home_url": "https://example.com/nginx",
	"content_url": "https://charts.bitnami.com/bitnami/nginx-1.2.3.tgz",
	"readme": "## nginx readme",
	"data": {"kubeVersion": "1.29.0"},
	"keywords": ["web", "server"],
	"maintainers": [{"name": "tester", "email": "tester@example.com"}],
	"available_versions": [
		{"version": "0.1.0", "app_version": "0.1", "ts": 1600000000},
		{"version": "1.2.3", "app_version": "1.25.0", "ts": 1700000000},
		{"version": "1.0.0", "app_version": "1.20.0", "ts": 1650000000}
	],
	"repository": {"name": "bitnami", "url": "https://charts.bitnami.com/bitnami", "kind": 0}
}`

func TestGetArtifactHubChartDetail(t *testing.T) {
	var mu sync.Mutex
	lastPath := ""
	startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastPath = r.URL.Path
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(artifactHubDetailBody))
	})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "/api/v1/packages/helm/bitnami/nginx", lastPath)

	var detail helmChartDetail
	decodeHelmJSON(t, recorder, &detail)

	require.Equal(t, "nginx", detail.Name)
	require.Equal(t, "1.2.3", detail.Version)
	require.Equal(t, "1.25.0", detail.AppVersion)
	require.Equal(t, "NGINX Open Source", detail.Description)
	require.Equal(t, "1.29.0", detail.KubeVersion)
	require.Equal(t, "https://example.com/nginx", detail.Home)
	require.Equal(t, "https://charts.bitnami.com/bitnami/nginx-1.2.3.tgz", detail.ChartURL)
	require.Equal(t, "https://artifacthub.io/image/logo-1", detail.Icon)
	require.Equal(t, "https://artifacthub.io/packages/helm/bitnami/nginx", detail.ArtifactHubURL)
	require.Equal(t, "## nginx readme", detail.Readme)
	require.Equal(t, []string{"web", "server"}, detail.Keywords)
	require.Len(t, detail.Maintainers, 1)
	require.Equal(t, "tester", detail.Maintainers[0].Name)
	require.Equal(t, "artifacthub", detail.Source)

	require.Len(t, detail.Versions, 3)
	require.Equal(t, "1.2.3", detail.Versions[0].Version)
	require.Equal(t, "1.0.0", detail.Versions[1].Version)
	require.Equal(t, "0.1.0", detail.Versions[2].Version)
	require.True(t, detail.Versions[0].PublishedAt.Equal(time.Unix(1700000000, 0)))
}

func TestGetArtifactHubChartVersionParam(t *testing.T) {
	var mu sync.Mutex
	lastPath := ""
	startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastPath = r.URL.Path
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(artifactHubDetailBody))
	})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx?version=0.1.0", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "/api/v1/packages/helm/bitnami/nginx/0.1.0", lastPath)
}

func TestGetArtifactHubChartErrors(t *testing.T) {
	t.Run("upstream failure returns 502", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
		require.Contains(t, recorder.Body.String(), "artifact hub request failed")
	})

	t.Run("invalid json returns 502", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not-json"))
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestGetArtifactHubChartContentValues(t *testing.T) {
	startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/packages/helm/"):
			_, _ = w.Write([]byte(artifactHubDetailBody))
		case strings.HasSuffix(r.URL.Path, "/values"):
			require.True(t, strings.HasSuffix(r.URL.Path, "/pkg-1/1.2.3/values"), "unexpected values path %s", r.URL.Path)
			_, _ = w.Write([]byte("replicaCount: 2\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/values", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var body helmChartContentResponse
	decodeHelmJSON(t, recorder, &body)
	require.Equal(t, "replicaCount: 2\n", body.Content)
	require.Empty(t, body.Templates)
}

func TestGetArtifactHubChartContentTemplates(t *testing.T) {
	deployment := base64.StdEncoding.EncodeToString([]byte("kind: Deployment\n"))
	service := base64.StdEncoding.EncodeToString([]byte("kind: Service\n"))
	startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/packages/helm/"):
			_, _ = w.Write([]byte(artifactHubDetailBody))
		case strings.HasSuffix(r.URL.Path, "/templates"):
			require.True(t, strings.HasSuffix(r.URL.Path, "/pkg-1/1.2.3/templates"), "unexpected templates path %s", r.URL.Path)
			_, _ = fmt.Fprintf(w, `{"templates":[{"name":"templates/deployment.yaml","data":%q},{"name":"./templates/service.yaml","data":%q}]}`, deployment, service)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/templates", "")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var body helmChartContentResponse
	decodeHelmJSON(t, recorder, &body)
	require.Len(t, body.Templates, 2)
	require.Equal(t, "deployment.yaml", body.Templates[0].Path)
	require.Equal(t, "kind: Deployment\n", body.Templates[0].Content)
	require.Equal(t, "service.yaml", body.Templates[1].Path)
	require.Equal(t, "kind: Service\n", body.Templates[1].Content)
}

func TestGetArtifactHubChartContentErrors(t *testing.T) {
	t.Run("unsupported content type returns 400 without upstream call", func(t *testing.T) {
		handler, _, calls := newArtifactHubSearchRecorder(http.StatusOK, nil, "{}")
		startArtifactHubTestServer(t, handler)
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/readme", "")
		require.Equal(t, http.StatusBadRequest, recorder.Code)
		require.Contains(t, recorder.Body.String(), "unsupported chart content")
		require.Equal(t, int64(0), calls())
	})

	t.Run("detail failure returns 502", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/values", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("values fetch failure returns 502", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/v1/packages/helm/") {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(artifactHubDetailBody))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/values", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("invalid base64 template payload returns 502", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasPrefix(r.URL.Path, "/api/v1/packages/helm/"):
				_, _ = w.Write([]byte(artifactHubDetailBody))
			case strings.HasSuffix(r.URL.Path, "/templates"):
				_, _ = w.Write([]byte(`{"templates":[{"name":"templates/broken.yaml","data":"!!not-base64!!"}]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/templates", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})
}

func TestGetArtifactHubChartContentEmptyPackage(t *testing.T) {
	t.Run("missing package id yields empty 200 response", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"name":"nginx","version":"1.2.3","repository":{"name":"bitnami","url":"https://example.com","kind":0}}`)
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/values", "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.JSONEq(t, `{}`, recorder.Body.String())
	})

	t.Run("missing version yields empty 200 response", func(t *testing.T) {
		startArtifactHubTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"package_id":"pkg-1","name":"nginx","repository":{"name":"bitnami","url":"https://example.com","kind":0}}`)
		})
		router := newHelmTestRouter(t, NewHelmChartHandler())

		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/artifacthub/bitnami/nginx/content/values", "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.JSONEq(t, `{}`, recorder.Body.String())
	})
}

func TestArtifactHubUpdatedAt(t *testing.T) {
	require.Nil(t, artifactHubUpdatedAt(0))
	require.Nil(t, artifactHubUpdatedAt(-42))

	got := artifactHubUpdatedAt(1700000000)
	require.NotNil(t, got)
	require.True(t, got.Equal(time.Unix(1700000000, 0)))
}

func TestArtifactHubIcon(t *testing.T) {
	require.Empty(t, artifactHubIcon(""))
	require.Equal(t, "https://artifacthub.io/image/logo-9", artifactHubIcon("logo-9"))
}

func TestArtifactHubKubeVersion(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "nil data", raw: "", want: ""},
		{name: "empty string", raw: `""`, want: ""},
		{name: "null literal", raw: `null`, want: ""},
		{name: "blank", raw: `  `, want: ""},
		{name: "kube version present", raw: `{"kubeVersion":"1.29.0"}`, want: "1.29.0"},
		{name: "other fields only", raw: `{"other":"value"}`, want: ""},
		{name: "invalid json", raw: `{"kubeVersion":`, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, artifactHubKubeVersion(jsonRaw(tt.raw)))
		})
	}
}

func jsonRaw(s string) []byte {
	if s == "" {
		return nil
	}
	return []byte(s)
}

func TestArtifactHubTemplates(t *testing.T) {
	t.Run("decodes base64 template payloads", func(t *testing.T) {
		payload := base64.StdEncoding.EncodeToString([]byte("kind: ConfigMap\n"))
		templates, err := artifactHubTemplates([]byte(fmt.Sprintf(`{"templates":[{"name":"templates/cm.yaml","data":%q}]}`, payload)))
		require.NoError(t, err)
		require.Len(t, templates, 1)
		require.Equal(t, "cm.yaml", templates[0].Path)
		require.Equal(t, "kind: ConfigMap\n", templates[0].Content)
	})

	t.Run("empty payload yields empty list", func(t *testing.T) {
		templates, err := artifactHubTemplates([]byte(`{"templates":[]}`))
		require.NoError(t, err)
		require.Empty(t, templates)
	})

	t.Run("invalid json returns error", func(t *testing.T) {
		_, err := artifactHubTemplates([]byte(`nope`))
		require.Error(t, err)
	})

	t.Run("invalid base64 returns error", func(t *testing.T) {
		_, err := artifactHubTemplates([]byte(`{"templates":[{"name":"templates/x.yaml","data":"###"}]}`))
		require.Error(t, err)
	})
}

func TestToArtifactHubChartDetailMapping(t *testing.T) {
	detail := toArtifactHubChartDetail(artifactHubPackageDetail{
		PackageID: "pkg-1",
		Name:      "nginx",
		Version:   "1.2.3",
		TS:        0,
		Repository: artifactHubRepository{
			Name: "team a",
			URL:  "https://charts.example.com",
			Kind: 0,
		},
		AvailableVersions: []artifactHubVersion{
			{Version: "1.0.0", TS: 100},
			{Version: "2.0.0", TS: 100},
			{Version: "0.1.0", TS: 300},
		},
	})

	require.Equal(t, "nginx", detail.Name)
	require.Equal(t, "team a", detail.RepositoryName)
	require.Empty(t, detail.Icon, "no logo image id must map to an empty icon")
	require.Nil(t, detail.UpdatedAt, "zero timestamp must map to a nil updated at")
	require.Equal(t, "https://artifacthub.io/packages/helm/team%20a/nginx", detail.ArtifactHubURL)

	// Equal publish times fall back to semver ordering, newest first.
	require.Len(t, detail.Versions, 3)
	require.Equal(t, "0.1.0", detail.Versions[0].Version)
	require.Equal(t, "2.0.0", detail.Versions[1].Version)
	require.Equal(t, "1.0.0", detail.Versions[2].Version)
}
