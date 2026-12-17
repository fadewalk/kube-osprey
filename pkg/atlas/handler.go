package atlas

import (
	"net/http"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
)

// Handler exposes the embedded AI Infra Atlas catalog and live stack scan.
type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

// GetCatalog returns the static Atlas catalog without touching the cluster.
func (h *Handler) GetCatalog(c *gin.Context) {
	cat := CatalogSnapshot()
	c.JSON(http.StatusOK, gin.H{
		"catalogVersion": cat.Version,
		"atlasUrl":       cat.Source,
		"layers":         Layers(),
		"components":     cat.Components,
	})
}

// GetStack matches the embedded Atlas catalog against what is installed in
// the current cluster. Read-only: it never installs, changes or deletes
// anything; recommendations are links to the Atlas explanations.
func (h *Handler) GetStack(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	report := Scan(c.Request.Context(), cs)
	c.JSON(http.StatusOK, report)
}

func clusterFrom(c *gin.Context) (*cluster.ClientSet, bool) {
	raw, exists := c.Get("cluster")
	if !exists {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster is not selected"})
		return nil, false
	}
	cs, ok := raw.(*cluster.ClientSet)
	if !ok || cs == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster is not available"})
		return nil, false
	}
	user, ok := c.MustGet("user").(model.User)
	if !ok || !rbac.CanAccessCluster(user, cs.Name) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return nil, false
	}
	return cs, true
}
