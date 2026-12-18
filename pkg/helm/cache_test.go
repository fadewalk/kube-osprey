package helm

import (
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/stretchr/testify/require"
	repo "helm.sh/helm/v4/pkg/repo/v1"
)

func TestLoadRepositoryIndexCaching(t *testing.T) {
	server := startHelmRepoTestServer(t,
		newHelmTestChart("demo", "0.2.0"),
		newHelmTestChart("demo", "0.1.0"),
	)
	handler := NewHelmChartHandler()
	repository := model.HelmRepository{Name: "demo-repo", URL: server.URL}

	first, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	require.NotNil(t, first.Entries["demo"])
	require.Len(t, first.Entries["demo"], 2)
	require.Equal(t, int64(1), server.indexFetches.Load())

	second, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	require.Same(t, first, second, "a fresh load within the TTL must return the cached index")
	require.Equal(t, int64(1), server.indexFetches.Load(), "cache hit must not refetch index.yaml")

	key := repositoryIndexCacheKey(repository)
	handler.indexCacheMu.Lock()
	cached := handler.indexCache[key]
	cached.expiresAt = time.Now().Add(-time.Second)
	handler.indexCache[key] = cached
	handler.indexCacheMu.Unlock()

	third, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	require.NotSame(t, first, third)
	require.Equal(t, int64(2), server.indexFetches.Load(), "an expired entry must refetch index.yaml")
}

func TestLoadRepositoryIndexError(t *testing.T) {
	handler := NewHelmChartHandler()
	repository := model.HelmRepository{Name: "broken", URL: closedServerURL(t)}

	_, err := handler.loadRepositoryIndex(repository)
	require.Error(t, err)
	require.Empty(t, handler.indexCache, "a failed load must not populate the cache")
}

func TestLoadChartContentWithoutURLs(t *testing.T) {
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	handler := NewHelmChartHandler()

	entry := &repo.ChartVersion{}
	content, err := handler.loadChartContent(model.HelmRepository{Name: "demo-repo", URL: server.URL}, entry)
	require.NoError(t, err)
	require.Equal(t, helmChartContent{}, content)
	require.Equal(t, int64(0), server.archiveFetches.Load())
	require.Empty(t, handler.contentCache, "an entry without URLs must not populate the cache")
}

func TestLoadChartContentArchiveExtraction(t *testing.T) {
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	handler := NewHelmChartHandler()
	repository := model.HelmRepository{Name: "demo-repo", URL: server.URL}

	indexFile, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	entry := indexFile.Entries["demo"][0]

	content, err := handler.loadChartContent(repository, entry)
	require.NoError(t, err)
	require.Equal(t, "# demo chart readme\n", content.Readme)
	require.Equal(t, "replicaCount: 1\n", content.Values)
	require.Len(t, content.Templates, 1)
	require.Equal(t, "deployment.yaml", content.Templates[0].Path)
	require.Equal(t, "apiVersion: apps/v1\nkind: Deployment\n", content.Templates[0].Content)
	require.NotNil(t, content.Metadata)
	require.Equal(t, "demo", content.Metadata.Name)
	require.Equal(t, "0.2.0", content.Metadata.Version)
	require.Equal(t, int64(1), server.archiveFetches.Load())

	_, err = handler.loadChartContent(repository, entry)
	require.NoError(t, err)
	require.Equal(t, int64(1), server.archiveFetches.Load(), "cache hit must not refetch the archive")
}

func TestLoadChartContentArchiveError(t *testing.T) {
	server := startBrokenArchiveRepoServer(t)
	handler := NewHelmChartHandler()
	repository := model.HelmRepository{Name: "broken", URL: server.URL}

	indexFile, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	entry := indexFile.Entries["demo"][0]
	require.NotEmpty(t, entry.URLs)

	_, err = handler.loadChartContent(repository, entry)
	require.Error(t, err)
	require.Empty(t, handler.contentCache, "a failed load must not populate the cache")
}

func TestClearRepositoryCache(t *testing.T) {
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	handler := NewHelmChartHandler()
	repository := model.HelmRepository{Name: "demo-repo", URL: server.URL}

	indexFile, err := handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	entry := indexFile.Entries["demo"][0]
	_, err = handler.loadChartContent(repository, entry)
	require.NoError(t, err)
	require.Equal(t, int64(1), server.indexFetches.Load())
	require.Equal(t, int64(1), server.archiveFetches.Load())
	require.Len(t, handler.indexCache, 1)
	require.Len(t, handler.contentCache, 1)

	handler.clearRepositoryCache(repository)
	require.Empty(t, handler.indexCache)
	require.Empty(t, handler.contentCache)

	// Both the index cache and the helmutil archive cache must have been
	// invalidated, so reloading hits the upstream server again.
	_, err = handler.loadRepositoryIndex(repository)
	require.NoError(t, err)
	require.Equal(t, int64(2), server.indexFetches.Load())

	_, err = handler.loadChartContent(repository, entry)
	require.NoError(t, err)
	require.Equal(t, int64(2), server.archiveFetches.Load())
}

func TestClearRepositoryCacheScopedToRepository(t *testing.T) {
	server := startHelmRepoTestServer(t, newHelmTestChart("demo", "0.2.0"))
	other := startHelmRepoTestServer(t, newHelmTestChart("other", "0.5.0"))
	handler := NewHelmChartHandler()
	demoRepository := model.HelmRepository{Name: "demo-repo", URL: server.URL}
	otherRepository := model.HelmRepository{Name: "other-repo", URL: other.URL}

	for _, repository := range []model.HelmRepository{demoRepository, otherRepository} {
		indexFile, err := handler.loadRepositoryIndex(repository)
		require.NoError(t, err)
		chartName := strings.TrimSuffix(repository.Name, "-repo")
		require.Len(t, indexFile.Entries[chartName], 1)
		_, err = handler.loadChartContent(repository, indexFile.Entries[chartName][0])
		require.NoError(t, err)
	}
	require.Len(t, handler.indexCache, 2)
	require.Len(t, handler.contentCache, 2)

	handler.clearRepositoryCache(demoRepository)
	require.Len(t, handler.indexCache, 1, "only the demo repository index entry must be cleared")
	require.Len(t, handler.contentCache, 1, "only the demo repository content entry must be cleared")
	_, ok := handler.indexCache[repositoryIndexCacheKey(otherRepository)]
	require.True(t, ok)
}

func TestChartContentCacheKeyResolvesURL(t *testing.T) {
	repository := model.HelmRepository{Name: "demo-repo", URL: "https://charts.example.com/repo"}
	entry := &repo.ChartVersion{URLs: []string{"demo-0.2.0.tgz"}}

	key := chartContentCacheKey(repository, entry)
	require.Equal(t, "https://charts.example.com/repo/demo-0.2.0.tgz", key.URL)
	require.False(t, key.PlainHTTP)

	absoluteEntry := &repo.ChartVersion{URLs: []string{"https://mirror.example.com/demo-0.2.0.tgz"}}
	require.Equal(t, "https://mirror.example.com/demo-0.2.0.tgz", chartContentCacheKey(repository, absoluteEntry).URL)

	plainHTTPRepository := model.HelmRepository{Name: "oci-repo", URL: "oci://registry.example.com/charts/app", PlainHTTP: true}
	require.True(t, chartContentCacheKey(plainHTTPRepository, absoluteEntry).PlainHTTP)
}
