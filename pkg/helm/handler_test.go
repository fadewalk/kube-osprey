package helm

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRegisterRoutesWiring(t *testing.T) {
	originalMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(originalMode) })

	router := gin.New()
	handler := NewHelmChartHandler()
	handler.RegisterRoutes(router.Group("/api"))
	handler.RegisterAdminRoutes(router.Group("/admin/api"))

	want := map[string]bool{
		"GET /api/charts":                                                true,
		"GET /api/charts/repositories":                                   true,
		"GET /api/charts/artifacthub":                                    true,
		"GET /api/charts/artifacthub/:repository/:name":                  true,
		"GET /api/charts/artifacthub/:repository/:name/content/:content": true,
		"GET /api/charts/:repository/:name":                              true,
		"GET /api/charts/:repository/:name/content/:content":             true,
		"GET /api/charts/:repository/:name/export":                       true,
		"POST /admin/api/charts/repositories":                            true,
		"DELETE /admin/api/charts/repositories/:id":                      true,
	}

	got := map[string]bool{}
	for _, route := range router.Routes() {
		got[route.Method+" "+route.Path] = true
	}
	require.Len(t, router.Routes(), len(want), "unexpected routes: %v", got)
	for route := range want {
		require.True(t, got[route], "missing route %s; registered: %v", route, got)
	}
}

func TestNewHelmChartHandlerDefaults(t *testing.T) {
	handler := NewHelmChartHandler()
	require.NotNil(t, handler.indexCache)
	require.NotNil(t, handler.contentCache)
	require.NotNil(t, handler.httpClient)
	require.Equal(t, 10*time.Second, handler.httpClient.Timeout)
}
