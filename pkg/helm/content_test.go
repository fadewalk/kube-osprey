package helm

import (
	"bytes"
	"fmt"
	"math/rand"
	"net/http"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/stretchr/testify/require"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	repo "helm.sh/helm/v4/pkg/repo/v1"
)

func TestListCharts(t *testing.T) {
	setupHelmTestDB(t)
	alphaServer := startHelmRepoTestServer(t,
		newHelmTestChart("demo", "0.2.0"),
		newHelmTestChart("demo", "0.1.0"),
	)
	betaServer := startHelmRepoTestServer(t, newHelmTestChart("other", "0.5.0"))
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: alphaServer.URL})
	createHelmTestRepository(t, model.HelmRepository{Name: "beta", URL: betaServer.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("aggregates repositories", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

		var body struct {
			Items []helmChart `json:"items"`
			Total int         `json:"total"`
		}
		decodeHelmJSON(t, recorder, &body)
		require.Len(t, body.Items, 2)
		require.Equal(t, 2, body.Total)

		byName := map[string]helmChart{}
		for _, item := range body.Items {
			byName[item.Name] = item
		}
		demo := byName["demo"]
		require.Equal(t, "alpha", demo.RepositoryName)
		require.Equal(t, uint(1), demo.RepositoryID)
		require.Equal(t, "demo", demo.Name)
		require.Equal(t, "0.2.0", demo.Version, "the newest version must be listed")
		require.Equal(t, "1.2.3", demo.AppVersion)
		require.Equal(t, "repository", demo.Source)
		require.Equal(t, alphaServer.URL+"/demo-0.2.0.tgz", demo.ChartURL)
		require.Equal(t, "https://example.com/demo.svg", demo.Icon)
		require.NotNil(t, demo.UpdatedAt)
		require.True(t, demo.UpdatedAt.Equal(helmRepoTestCreated))

		other := byName["other"]
		require.Equal(t, "beta", other.RepositoryName)
		require.Equal(t, "0.5.0", other.Version)
	})

	t.Run("filters by repository", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts?repository=alpha", "")
		require.Equal(t, http.StatusOK, recorder.Code)

		var body struct {
			Items []helmChart `json:"items"`
			Total int         `json:"total"`
		}
		decodeHelmJSON(t, recorder, &body)
		require.Len(t, body.Items, 1)
		require.Equal(t, "demo", body.Items[0].Name)

		unknown := performHelmRequest(t, router, http.MethodGet, "/api/charts?repository=ghost", "")
		require.Equal(t, http.StatusOK, unknown.Code)
		decodeHelmJSON(t, unknown, &body)
		require.Empty(t, body.Items)
		require.Equal(t, 0, body.Total)
	})

	t.Run("filters by query", func(t *testing.T) {
		tests := []struct {
			query      string
			target     string
			wantCharts []string
		}{
			{query: "demo", target: "/api/charts?q=demo", wantCharts: []string{"demo"}},
			{query: "DEMO", target: "/api/charts?q=DEMO", wantCharts: []string{"demo"}},
			{query: "other", target: "/api/charts?q=other", wantCharts: []string{"other"}},
			{query: "repository name", target: "/api/charts?q=alpha", wantCharts: []string{"demo"}},
			{query: "nomatch", target: "/api/charts?q=nomatch", wantCharts: nil},
			{query: "blank", target: "/api/charts?q=%20%20", wantCharts: []string{"demo", "other"}},
		}
		for _, tt := range tests {
			recorder := performHelmRequest(t, router, http.MethodGet, tt.target, "")
			require.Equal(t, http.StatusOK, recorder.Code)

			var body struct {
				Items []helmChart `json:"items"`
				Total int         `json:"total"`
			}
			decodeHelmJSON(t, recorder, &body)
			names := make([]string, 0, len(body.Items))
			for _, item := range body.Items {
				names = append(names, item.Name)
			}
			require.ElementsMatch(t, tt.wantCharts, names)
		}
	})

	t.Run("repository load failure returns 500", func(t *testing.T) {
		createHelmTestRepository(t, model.HelmRepository{Name: "broken", URL: closedServerURL(t)})
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts", "")
		require.Equal(t, http.StatusInternalServerError, recorder.Code)
		require.Contains(t, recorder.Body.String(), "error")
	})
}

func TestGetChart(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t,
		newHelmTestChart("demo", "0.2.0"),
		newHelmTestChart("demo", "0.1.0"),
	)
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	createHelmTestRepository(t, model.HelmRepository{Name: "broken-index", URL: closedServerURL(t)})
	brokenArchive := startBrokenArchiveRepoServer(t)
	createHelmTestRepository(t, model.HelmRepository{Name: "broken-archive", URL: brokenArchive.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("unknown repository returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/ghost/demo", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
		require.Contains(t, recorder.Body.String(), "repository not found")
	})

	t.Run("unknown chart returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/nothere", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("unknown version returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo?version=9.9.9", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("index load failure returns 500", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/broken-index/demo", "")
		require.Equal(t, http.StatusInternalServerError, recorder.Code)
	})

	t.Run("archive load failure returns 500", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/broken-archive/demo", "")
		require.Equal(t, http.StatusInternalServerError, recorder.Code)
	})

	t.Run("latest version by default", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

		var detail helmChartDetail
		decodeHelmJSON(t, recorder, &detail)
		require.Equal(t, "demo", detail.Name)
		require.Equal(t, "0.2.0", detail.Version)
		require.Equal(t, "demo chart for tests", detail.Description)
		require.Equal(t, ">=1.20.0-0", detail.KubeVersion)
		require.Equal(t, "https://example.com/demo", detail.Home)
		require.Equal(t, "# demo chart readme\n", detail.Readme)
		require.Equal(t, []string{"testing", "demo"}, detail.Keywords)
		require.Len(t, detail.Maintainers, 1)
		require.Equal(t, "tester", detail.Maintainers[0].Name)

		require.Len(t, detail.Versions, 2)
		require.Equal(t, "0.2.0", detail.Versions[0].Version)
		require.Equal(t, "0.1.0", detail.Versions[1].Version)
		require.True(t, detail.Versions[0].PublishedAt.Equal(helmRepoTestCreated))
	})

	t.Run("explicit version", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo?version=0.1.0", "")
		require.Equal(t, http.StatusOK, recorder.Code)

		var detail helmChartDetail
		decodeHelmJSON(t, recorder, &detail)
		require.Equal(t, "0.1.0", detail.Version)
	})
}

func TestGetChartOCIMetadataFixup(t *testing.T) {
	setupHelmTestDB(t)

	seedOCICaches := func(name, repositoryURL string) *HelmChartHandler {
		handler := NewHelmChartHandler()
		repository := model.HelmRepository{Name: name, URL: repositoryURL}
		entry := &repo.ChartVersion{
			Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "app", Version: "0.2.0"},
			URLs:     []string{repositoryURL + ":0.2.0"},
			Created:  helmRepoTestCreated,
		}
		indexFile := &repo.IndexFile{Entries: map[string]repo.ChartVersions{"app": {entry}}}
		handler.indexCache[repositoryIndexCacheKey(repository)] = cachedRepositoryIndex{
			indexFile: indexFile, expiresAt: time.Now().Add(time.Hour),
		}
		handler.contentCache[chartContentCacheKey(repository, entry)] = cachedChartContent{
			content: helmChartContent{
				Readme:   "oci readme",
				Metadata: &chart.Metadata{APIVersion: chart.APIVersionV2, Name: "archived-name", Version: "9.9.9", Description: "full archive description", AppVersion: "3.3.3"},
			},
			expiresAt: time.Now().Add(time.Hour),
		}
		createHelmTestRepository(t, repository)
		return handler
	}

	t.Run("oci repositories adopt archive metadata with entry identity", func(t *testing.T) {
		router := newHelmTestRouter(t, seedOCICaches("oci-repo", "oci://registry.example.com/charts/app"))
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/oci-repo/app", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

		var detail helmChartDetail
		decodeHelmJSON(t, recorder, &detail)
		require.Equal(t, "app", detail.Name, "the entry name must win over the archive metadata")
		require.Equal(t, "0.2.0", detail.Version, "the entry version must win over the archive metadata")
		require.Equal(t, "full archive description", detail.Description, "the archive metadata must enrich the sparse index entry")
		require.Equal(t, "3.3.3", detail.AppVersion)
		require.Equal(t, "oci readme", detail.Readme)
	})

	t.Run("non oci repositories keep the index entry metadata", func(t *testing.T) {
		router := newHelmTestRouter(t, seedOCICaches("https-repo", "https://charts.example.com/repo"))
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/https-repo/app", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

		var detail helmChartDetail
		decodeHelmJSON(t, recorder, &detail)
		require.Equal(t, "app", detail.Name)
		require.Equal(t, "0.2.0", detail.Version)
		require.Empty(t, detail.Description, "archive metadata must not leak into non-OCI responses")
		require.Equal(t, "oci readme", detail.Readme)
	})
}

func TestGetChartContent(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	brokenArchive := startBrokenArchiveRepoServer(t)
	createHelmTestRepository(t, model.HelmRepository{Name: "broken-archive", URL: brokenArchive.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("unsupported content returns 400", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo/content/readme", "")
		require.Equal(t, http.StatusBadRequest, recorder.Code)
		require.Contains(t, recorder.Body.String(), "unsupported chart content")
	})

	t.Run("unknown repository returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/ghost/demo/content/values", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("unknown chart returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/nothere/content/values", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("values returns the raw values file", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo/content/values", "")
		require.Equal(t, http.StatusOK, recorder.Code)

		var body helmChartContentResponse
		decodeHelmJSON(t, recorder, &body)
		require.Equal(t, "replicaCount: 1\n", body.Content)
		require.Empty(t, body.Templates)
	})

	t.Run("templates returns decoded templates", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo/content/templates", "")
		require.Equal(t, http.StatusOK, recorder.Code)

		var body helmChartContentResponse
		decodeHelmJSON(t, recorder, &body)
		require.Len(t, body.Templates, 1)
		require.Equal(t, "deployment.yaml", body.Templates[0].Path)
		require.Equal(t, "apiVersion: apps/v1\nkind: Deployment\n", body.Templates[0].Content)
	})

	t.Run("archive load failure returns 500", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/broken-archive/demo/content/values", "")
		require.Equal(t, http.StatusInternalServerError, recorder.Code)
	})
}

func TestExportChart(t *testing.T) {
	setupHelmTestDB(t)
	server := startHelmRepoTestServer(t,
		newHelmTestChart("demo", "0.2.0"),
		newHelmTestChart("demo", "0.1.0"),
	)
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	createHelmTestRepository(t, model.HelmRepository{Name: "broken-index", URL: closedServerURL(t)})
	brokenArchive := startBrokenArchiveRepoServer(t)
	createHelmTestRepository(t, model.HelmRepository{Name: "broken-archive", URL: brokenArchive.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	t.Run("unknown repository returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/ghost/demo/export", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("unknown chart returns 404", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/nothere/export", "")
		require.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("index load failure returns 502", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/broken-index/demo/export", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("archive load failure returns 502", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/broken-archive/demo/export", "")
		require.Equal(t, http.StatusBadGateway, recorder.Code)
	})

	t.Run("streams the packaged chart archive", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo/export", "")
		require.Equal(t, http.StatusOK, recorder.Code)
		require.Equal(t, "application/gzip", recorder.Header().Get("Content-Type"))
		require.Equal(t, `attachment; filename="demo-0.2.0.tgz"`, recorder.Header().Get("Content-Disposition"))
		require.NotEmpty(t, recorder.Body.Bytes())

		exported, err := loader.LoadArchive(bytes.NewReader(recorder.Body.Bytes()))
		require.NoError(t, err)
		require.Equal(t, "demo", exported.Name())
		require.Equal(t, "0.2.0", exported.Metadata.Version)
	})

	t.Run("explicit version", func(t *testing.T) {
		recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/demo/export?version=0.1.0", "")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.Equal(t, `attachment; filename="demo-0.1.0.tgz"`, recorder.Header().Get("Content-Disposition"))
	})
}

func TestExportChartSizeLimit(t *testing.T) {
	setupHelmTestDB(t)

	// 14 x 5 MiB chunks of incompressible data (~70 MiB): each file stays
	// under helm's per-file decompression limit while the packaged archive
	// still crosses the 64 MiB export limit after gzip.
	chunk := make([]byte, 5<<20)
	rng := rand.New(rand.NewSource(42)) //nolint:gosec
	_, _ = rng.Read(chunk)

	bigChart := newHelmTestChart("big", "1.0.0")
	for i := range 14 {
		name := fmt.Sprintf("data/payload-%02d.bin", i)
		bigChart.Files = append(bigChart.Files, &common.File{Name: name, Data: chunk})
	}
	server := startHelmRepoTestServer(t, bigChart)
	createHelmTestRepository(t, model.HelmRepository{Name: "alpha", URL: server.URL})
	router := newHelmTestRouter(t, NewHelmChartHandler())

	recorder := performHelmRequest(t, router, http.MethodGet, "/api/charts/alpha/big/export", "")
	require.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "64 MiB export limit")
}

func TestGetChartEntry(t *testing.T) {
	semverIndex := &repo.IndexFile{Entries: map[string]repo.ChartVersions{
		"demo": {
			{Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "demo", Version: "0.2.0"}},
			{Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "demo", Version: "0.1.0"}},
		},
	}}

	t.Run("empty version resolves the newest entry", func(t *testing.T) {
		entry, err := getChartEntry(semverIndex, "demo", "")
		require.NoError(t, err)
		require.Equal(t, "0.2.0", entry.Version)
	})

	t.Run("exact version resolves the matching entry", func(t *testing.T) {
		entry, err := getChartEntry(semverIndex, "demo", "0.1.0")
		require.NoError(t, err)
		require.Equal(t, "0.1.0", entry.Version)
	})

	t.Run("missing chart errors", func(t *testing.T) {
		entry, err := getChartEntry(semverIndex, "ghost", "")
		require.Error(t, err)
		require.Nil(t, entry)
	})

	t.Run("missing version errors", func(t *testing.T) {
		_, err := getChartEntry(semverIndex, "demo", "9.9.9")
		require.Error(t, err)
	})

	t.Run("empty version list errors", func(t *testing.T) {
		emptyIndex := &repo.IndexFile{Entries: map[string]repo.ChartVersions{"demo": {}}}
		entry, err := getChartEntry(emptyIndex, "demo", "")
		require.Error(t, err)
		require.Nil(t, entry)
	})

	t.Run("non semver entries fall back to the first entry", func(t *testing.T) {
		legacyIndex := &repo.IndexFile{Entries: map[string]repo.ChartVersions{
			"legacy": {
				{Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "legacy", Version: "latest"}},
				{Metadata: &chart.Metadata{APIVersion: chart.APIVersionV1, Name: "legacy", Version: "snapshot"}},
			},
		}}
		entry, err := getChartEntry(legacyIndex, "legacy", "")
		require.NoError(t, err)
		require.Equal(t, "latest", entry.Version)
	})
}

func TestToHelmChart(t *testing.T) {
	repository := model.HelmRepository{Model: model.Model{ID: 7}, Name: "alpha", URL: "https://charts.example.com/repo"}
	generated := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	created := time.Date(2025, 6, 1, 12, 30, 0, 0, time.UTC)
	entry := &repo.ChartVersion{
		Metadata: &chart.Metadata{
			APIVersion:  chart.APIVersionV2,
			Name:        "demo",
			Version:     "0.2.0",
			AppVersion:  "1.2.3",
			KubeVersion: ">=1.20.0-0",
			Description: "a demo chart",
			Home:        "https://example.com/demo",
			Sources:     []string{"https://github.com/example/demo"},
			Keywords:    []string{"demo"},
			Maintainers: []*chart.Maintainer{{Name: "tester"}},
			Deprecated:  true,
		},
		URLs:    []string{"demo-0.2.0.tgz"},
		Created: created,
	}

	got := toHelmChart(repository, generated, entry)
	require.Equal(t, uint(7), got.RepositoryID)
	require.Equal(t, "alpha", got.RepositoryName)
	require.Equal(t, "https://charts.example.com/repo", got.RepositoryURL)
	require.Equal(t, "repository", got.Source)
	require.Equal(t, "demo", got.Name)
	require.Equal(t, "0.2.0", got.Version)
	require.Equal(t, "1.2.3", got.AppVersion)
	require.Equal(t, ">=1.20.0-0", got.KubeVersion)
	require.Equal(t, "a demo chart", got.Description)
	require.Equal(t, "https://example.com/demo", got.Home)
	require.Equal(t, []string{"https://github.com/example/demo"}, got.Sources)
	require.Equal(t, []string{"demo"}, got.Keywords)
	require.True(t, got.Deprecated)
	require.Equal(t, "https://charts.example.com/repo/demo-0.2.0.tgz", got.ChartURL)
	require.NotNil(t, got.UpdatedAt)
	require.True(t, got.UpdatedAt.Equal(created))

	entryWithoutURLs := &repo.ChartVersion{Metadata: entry.Metadata}
	got = toHelmChart(repository, generated, entryWithoutURLs)
	require.Empty(t, got.ChartURL)
}

func TestCompareTimes(t *testing.T) {
	earlier := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	later := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	require.Equal(t, 0, compareTimes(nil, nil))
	require.Equal(t, -1, compareTimes(nil, &earlier))
	require.Equal(t, 1, compareTimes(&earlier, nil))
	require.Equal(t, 1, compareTimes(&later, &earlier))
	require.Equal(t, -1, compareTimes(&earlier, &later))
	require.Equal(t, 0, compareTimes(&earlier, &earlier))
}

func TestCompareChartVersions(t *testing.T) {
	require.Equal(t, 0, compareChartVersions("1.2.3", "1.2.3"))
	require.Equal(t, -1, compareChartVersions("1.2.3", "1.10.0"))
	require.Equal(t, 1, compareChartVersions("2.0.0", "1.9.9"))
	require.Equal(t, 1, compareChartVersions("1.0.0", "latest"), "semver sorts above non-semver")
	require.Equal(t, -1, compareChartVersions("latest", "1.0.0"))
	require.Equal(t, 1, compareChartVersions("beta", "alpha"), "both non-semver falls back to string compare")
	require.Equal(t, 0, compareChartVersions("beta", "beta"))
}

func TestSortHelmChartVersions(t *testing.T) {
	older := time.Unix(100, 0)
	newer := time.Unix(200, 0)
	versions := []helmChartVersion{
		{Version: "1.0.0", PublishedAt: &older},
		{Version: "0.9.0"},
		{Version: "3.0.0", PublishedAt: &newer},
		{Version: "2.0.0", PublishedAt: &newer},
		{Version: "1.5.0", PublishedAt: &older},
	}

	sortHelmChartVersions(versions)
	require.Equal(t, "3.0.0", versions[0].Version)
	require.Equal(t, "2.0.0", versions[1].Version, "equal times tiebreak on semver")
	require.Equal(t, "1.5.0", versions[2].Version)
	require.Equal(t, "1.0.0", versions[3].Version)
	require.Equal(t, "0.9.0", versions[4].Version, "nil publish time sorts last")
}

func TestChartUpdatedAt(t *testing.T) {
	created := time.Date(2025, 6, 1, 12, 30, 0, 0, time.UTC)
	generated := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)

	got := chartUpdatedAt(generated, &repo.ChartVersion{Created: created})
	require.NotNil(t, got)
	require.True(t, got.Equal(created))

	got = chartUpdatedAt(generated, &repo.ChartVersion{})
	require.NotNil(t, got)
	require.True(t, got.Equal(generated))

	require.Nil(t, chartUpdatedAt(time.Time{}, &repo.ChartVersion{}))
}

func TestFindReadme(t *testing.T) {
	files := []*common.File{
		nil,
		{Name: "NOTICE.txt", Data: []byte("notice")},
		{Name: "README.md", Data: []byte("markdown readme")},
	}
	require.Equal(t, "markdown readme", findReadme(files))
	require.Equal(t, "text readme", findReadme([]*common.File{{Name: "readme.txt", Data: []byte("text readme")}}))
	require.Equal(t, "bare readme", findReadme([]*common.File{{Name: "Readme", Data: []byte("bare readme")}}))
	require.Empty(t, findReadme([]*common.File{{Name: "values.yaml", Data: []byte("replicaCount: 1")}}))
	require.Empty(t, findReadme(nil))
}

func TestChartValues(t *testing.T) {
	t.Run("raw values file wins", func(t *testing.T) {
		loaded := &chart.Chart{
			Raw:    []*common.File{{Name: "values.yaml", Data: []byte("raw: true\n")}},
			Values: map[string]interface{}{"parsed": true},
		}
		got, err := chartValues(loaded)
		require.NoError(t, err)
		require.Equal(t, "raw: true\n", got)
	})

	t.Run("yml extension also matches", func(t *testing.T) {
		loaded := &chart.Chart{Raw: []*common.File{{Name: "VALUES.YML", Data: []byte("fromYml: true\n")}}}
		got, err := chartValues(loaded)
		require.NoError(t, err)
		require.Equal(t, "fromYml: true\n", got)
	})

	t.Run("values map is marshalled when no raw file exists", func(t *testing.T) {
		loaded := &chart.Chart{Values: map[string]interface{}{"replicaCount": 1}}
		got, err := chartValues(loaded)
		require.NoError(t, err)
		require.Equal(t, "replicaCount: 1\n", got)
	})

	t.Run("empty chart yields empty string", func(t *testing.T) {
		got, err := chartValues(&chart.Chart{})
		require.NoError(t, err)
		require.Empty(t, got)
	})
}

func TestChartTemplatesAndPaths(t *testing.T) {
	require.Equal(t, "deployment.yaml", chartTemplatePath("templates/deployment.yaml"))
	require.Equal(t, "service.yaml", chartTemplatePath("./templates/service.yaml"))
	require.Equal(t, "nested/configmap.yaml", chartTemplatePath("templates/nested/configmap.yaml"))
	require.Equal(t, "raw.yaml", chartTemplatePath("raw.yaml"))
	require.Equal(t, "", chartTemplatePath("templates/"))

	templates := chartTemplates([]*common.File{
		nil,
		{Name: "templates/deployment.yaml", Data: []byte("kind: Deployment")},
		{Name: "templates/svc.yaml", Data: []byte("kind: Service")},
	})
	require.Len(t, templates, 2)
	require.Equal(t, "deployment.yaml", templates[0].Path)
	require.Equal(t, "kind: Deployment", templates[0].Content)
	require.Equal(t, "svc.yaml", templates[1].Path)

	require.Empty(t, chartTemplates(nil))
}

func TestHelmChartMatchesQuery(t *testing.T) {
	item := helmChart{
		Name:           "nginx-ingress",
		RepositoryName: "ingress",
		Version:        "1.2.3",
		Description:    "ingress controller",
		AppVersion:     "1.25",
		Keywords:       []string{"proxy", "edge"},
	}
	require.True(t, helmChartMatchesQuery(item, "nginx"))
	require.True(t, helmChartMatchesQuery(item, "ingress"))
	require.True(t, helmChartMatchesQuery(item, "1.2.3"))
	require.True(t, helmChartMatchesQuery(item, "controller"))
	require.True(t, helmChartMatchesQuery(item, "proxy"))
	require.False(t, helmChartMatchesQuery(item, "postgres"))
}
