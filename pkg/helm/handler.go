package helm

import (
	"net/http"
	"sync"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/helmutil"
	"github.com/gin-gonic/gin"
)

type HelmChartHandler struct {
	indexCacheMu   sync.Mutex
	indexCache     map[helmutil.RepositoryCacheKey]cachedRepositoryIndex
	contentCacheMu sync.Mutex
	contentCache   map[helmutil.RepositoryCacheKey]cachedChartContent
	httpClient     *http.Client
}

func NewHelmChartHandler() *HelmChartHandler {
	return &HelmChartHandler{
		indexCache:   map[helmutil.RepositoryCacheKey]cachedRepositoryIndex{},
		contentCache: map[helmutil.RepositoryCacheKey]cachedChartContent{},
		httpClient:   &http.Client{Timeout: 10 * time.Second},
	}
}

func (h *HelmChartHandler) RegisterRoutes(group *gin.RouterGroup) {
	g := group.Group("/charts")
	g.GET("/repositories", h.ListRepositories)
	g.GET("/artifacthub", h.ListArtifactHubCharts)
	g.GET("", h.ListCharts)
	g.GET("/artifacthub/:repository/:name/content/:content", h.GetArtifactHubChartContent)
	g.GET("/artifacthub/:repository/:name", h.GetArtifactHubChart)
	g.GET("/:repository/:name/content/:content", h.GetChartContent)
	g.GET("/:repository/:name/export", h.ExportChart)
	g.GET("/:repository/:name", h.GetChart)
}

func (h *HelmChartHandler) RegisterAdminRoutes(group *gin.RouterGroup) {
	g := group.Group("/charts")
	g.POST("/repositories", h.CreateRepository)
	g.DELETE("/repositories/:id", h.DeleteRepository)
}
