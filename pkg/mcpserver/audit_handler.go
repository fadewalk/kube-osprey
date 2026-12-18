package mcpserver

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
)

// maxMCPAuditLogPageSize caps how many rows a single admin query may return.
const maxMCPAuditLogPageSize = 100

// ListMCPAuditLogs serves GET /api/v1/admin/mcp-audit-logs: a paginated,
// filterable admin view over the MCP tool-call audit trail. It is registered
// in the adminAPI group behind RequireAuth + RequireAdmin, mirroring
// audit.ListAuditLogs for the resource history trail.
func ListMCPAuditLogs(c *gin.Context) {
	if model.DB == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database is not configured"})
		return
	}

	page := 1
	size := 20
	if p := strings.TrimSpace(c.Query("page")); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil && parsed > 0 {
			page = parsed
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid page parameter"})
			return
		}
	}
	if s := strings.TrimSpace(c.Query("pageSize")); s != "" {
		if parsed, err := strconv.Atoi(s); err == nil && parsed > 0 {
			size = parsed
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid pageSize parameter"})
			return
		}
	}
	// Cap the page size so a single request cannot pull the whole audit table.
	if size > maxMCPAuditLogPageSize {
		size = maxMCPAuditLogPageSize
	}

	username := strings.TrimSpace(c.Query("username"))
	toolName := strings.TrimSpace(c.Query("toolName"))
	clusterName := strings.TrimSpace(c.Query("clusterName"))

	var success *bool
	if s := strings.TrimSpace(c.Query("success")); s != "" {
		parsed, err := strconv.ParseBool(s)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid success parameter"})
			return
		}
		success = &parsed
	}

	query := model.DB.Model(&model.MCPAuditLog{})
	if username != "" {
		query = query.Where("username LIKE ?", "%"+username+"%")
	}
	if toolName != "" {
		query = query.Where("tool_name = ?", toolName)
	}
	if clusterName != "" {
		query = query.Where("cluster_name = ?", clusterName)
	}
	if success != nil {
		query = query.Where("success = ?", *success)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	logs := []model.MCPAuditLog{}
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * size).Limit(size).Find(&logs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data":     logs,
		"total":    total,
		"page":     page,
		"pageSize": size,
	})
}
