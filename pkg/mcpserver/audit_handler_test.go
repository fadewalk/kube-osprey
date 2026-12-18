package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/auth"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type mcpAuditListResponse struct {
	Data     []model.MCPAuditLog `json:"data"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

func setupMCPAuditTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	originalDB := model.DB
	originalGinMode := gin.Mode()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("getting test database handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.MCPAuditLog{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() {
		model.DB = originalDB
		gin.SetMode(originalGinMode)
		_ = sqlDB.Close()
	})
	return db
}

func seedMCPAuditLogs(t *testing.T, db *gorm.DB, entries []model.MCPAuditLog) {
	t.Helper()
	for i := range entries {
		if err := db.Create(&entries[i]).Error; err != nil {
			t.Fatalf("seeding MCP audit log: %v", err)
		}
	}
}

func newMCPAuditRouter() *gin.Engine {
	router := gin.New()
	router.GET("/mcp-audit-logs", ListMCPAuditLogs)
	return router
}

func performMCPAuditRequest(router *gin.Engine, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}

func decodeMCPAuditList(t *testing.T, response *httptest.ResponseRecorder) mcpAuditListResponse {
	t.Helper()
	var body mcpAuditListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding list response: %v; body=%s", err, response.Body.String())
	}
	return body
}

func TestListMCPAuditLogsPaginationAndOrdering(t *testing.T) {
	db := setupMCPAuditTestDB(t)
	router := newMCPAuditRouter()

	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	entries := make([]model.MCPAuditLog, 0, 25)
	for i := 0; i < 25; i++ {
		entries = append(entries, model.MCPAuditLog{
			CreatedAt:   base.Add(time.Duration(i) * time.Minute),
			UserID:      uint(i + 1),
			Username:    fmt.Sprintf("user%02d", i),
			ToolName:    "list_pods",
			ClusterName: "prod",
		})
	}
	seedMCPAuditLogs(t, db, entries)

	t.Run("defaults to page 1 with pageSize 20 newest first", func(t *testing.T) {
		response := performMCPAuditRequest(router, "/mcp-audit-logs")
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		body := decodeMCPAuditList(t, response)
		if body.Page != 1 || body.PageSize != 20 || body.Total != 25 {
			t.Fatalf("page/pageSize/total = %d/%d/%d, want 1/20/25", body.Page, body.PageSize, body.Total)
		}
		if len(body.Data) != 20 {
			t.Fatalf("data length = %d, want 20", len(body.Data))
		}
		if body.Data[0].ID != 25 || body.Data[19].ID != 6 {
			t.Fatalf("first/last IDs = %d/%d, want 25/6 (created_at DESC)", body.Data[0].ID, body.Data[19].ID)
		}
	})

	t.Run("second page returns the oldest rows", func(t *testing.T) {
		response := performMCPAuditRequest(router, "/mcp-audit-logs?page=2")
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		body := decodeMCPAuditList(t, response)
		if body.Page != 2 || body.Total != 25 || len(body.Data) != 5 {
			t.Fatalf("page/total/len = %d/%d/%d, want 2/25/5", body.Page, body.Total, len(body.Data))
		}
		if body.Data[0].ID != 5 || body.Data[4].ID != 1 {
			t.Fatalf("first/last IDs = %d/%d, want 5/1", body.Data[0].ID, body.Data[4].ID)
		}
	})

	t.Run("page past the end is empty but reports the full total", func(t *testing.T) {
		response := performMCPAuditRequest(router, "/mcp-audit-logs?page=9&pageSize=10")
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		body := decodeMCPAuditList(t, response)
		if body.Total != 25 || len(body.Data) != 0 {
			t.Fatalf("total/len = %d/%d, want 25/0", body.Total, len(body.Data))
		}
	})
}

func TestListMCPAuditLogsOrderingTieBreak(t *testing.T) {
	db := setupMCPAuditTestDB(t)
	router := newMCPAuditRouter()

	tied := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	seedMCPAuditLogs(t, db, []model.MCPAuditLog{
		{CreatedAt: tied, Username: "alice", ToolName: "list_pods", ClusterName: "prod"},
		{CreatedAt: tied, Username: "bob", ToolName: "list_pods", ClusterName: "prod"},
		{CreatedAt: tied, Username: "carol", ToolName: "list_pods", ClusterName: "prod"},
	})

	response := performMCPAuditRequest(router, "/mcp-audit-logs")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	body := decodeMCPAuditList(t, response)
	if len(body.Data) != 3 {
		t.Fatalf("data length = %d, want 3", len(body.Data))
	}
	if body.Data[0].ID != 3 || body.Data[1].ID != 2 || body.Data[2].ID != 1 {
		t.Fatalf("IDs = %d/%d/%d, want 3/2/1 (id DESC tie-break)", body.Data[0].ID, body.Data[1].ID, body.Data[2].ID)
	}
}

func TestListMCPAuditLogFilters(t *testing.T) {
	db := setupMCPAuditTestDB(t)
	router := newMCPAuditRouter()

	base := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	seedMCPAuditLogs(t, db, []model.MCPAuditLog{
		{CreatedAt: base, Username: "alice", ToolName: "list_pods", ClusterName: "prod", Success: true},
		{CreatedAt: base.Add(time.Minute), Username: "alicia", ToolName: "list_pods", ClusterName: "dev", Success: true},
		{CreatedAt: base.Add(2 * time.Minute), Username: "bob", ToolName: "get_nodes", ClusterName: "prod", Success: false, ErrorMessage: "boom"},
	})

	cases := []struct {
		name      string
		query     string
		wantTotal int64
	}{
		{name: "username substring", query: "username=ali", wantTotal: 2},
		{name: "username exact", query: "username=alice", wantTotal: 1},
		{name: "toolName", query: "toolName=list_pods", wantTotal: 2},
		{name: "clusterName", query: "clusterName=prod", wantTotal: 2},
		{name: "success true", query: "success=true", wantTotal: 2},
		{name: "success false", query: "success=false", wantTotal: 1},
		{name: "combined toolName and clusterName", query: "toolName=list_pods&clusterName=prod", wantTotal: 1},
		{name: "no matches", query: "toolName=missing_tool", wantTotal: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := performMCPAuditRequest(router, "/mcp-audit-logs?"+tc.query)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
			}
			body := decodeMCPAuditList(t, response)
			if body.Total != tc.wantTotal || int64(len(body.Data)) != tc.wantTotal {
				t.Fatalf("total/len = %d/%d, want %d/%d", body.Total, len(body.Data), tc.wantTotal, tc.wantTotal)
			}
		})
	}

	t.Run("success false returns the failed record with its error", func(t *testing.T) {
		response := performMCPAuditRequest(router, "/mcp-audit-logs?success=false")
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		body := decodeMCPAuditList(t, response)
		if len(body.Data) != 1 || body.Data[0].Username != "bob" || body.Data[0].ErrorMessage != "boom" {
			t.Fatalf("failed record = %#v", body.Data)
		}
	})
}

func TestListMCPAuditLogsParameterValidation(t *testing.T) {
	setupMCPAuditTestDB(t)
	router := newMCPAuditRouter()

	cases := []struct {
		name  string
		query string
	}{
		{name: "page not a number", query: "page=abc"},
		{name: "page zero", query: "page=0"},
		{name: "page negative", query: "page=-1"},
		{name: "pageSize not a number", query: "pageSize=abc"},
		{name: "pageSize zero", query: "pageSize=0"},
		{name: "pageSize negative", query: "pageSize=-5"},
		{name: "success not a boolean", query: "success=maybe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := performMCPAuditRequest(router, "/mcp-audit-logs?"+tc.query)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
			}
			var body struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error == "" {
				t.Fatalf("error body = %s", response.Body.String())
			}
		})
	}
}

func TestListMCPAuditLogsPageSizeClamp(t *testing.T) {
	db := setupMCPAuditTestDB(t)
	router := newMCPAuditRouter()

	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	entries := make([]model.MCPAuditLog, 0, 150)
	for i := 0; i < 150; i++ {
		entries = append(entries, model.MCPAuditLog{
			CreatedAt:   base.Add(time.Duration(i) * time.Second),
			Username:    fmt.Sprintf("user%03d", i),
			ToolName:    "list_pods",
			ClusterName: "prod",
		})
	}
	seedMCPAuditLogs(t, db, entries)

	response := performMCPAuditRequest(router, "/mcp-audit-logs?pageSize=500")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	body := decodeMCPAuditList(t, response)
	if body.PageSize != 100 || body.Total != 150 || len(body.Data) != 100 {
		t.Fatalf("pageSize/total/len = %d/%d/%d, want 100/150/100", body.PageSize, body.Total, len(body.Data))
	}
	if body.Data[0].ID != 150 {
		t.Fatalf("newest ID = %d, want 150", body.Data[0].ID)
	}
}

func TestListMCPAuditLogsRequiresDatabase(t *testing.T) {
	setupMCPAuditTestDB(t)
	originalDB := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = originalDB })

	router := newMCPAuditRouter()
	response := performMCPAuditRequest(router, "/mcp-audit-logs")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusServiceUnavailable, response.Body.String())
	}
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error == "" {
		t.Fatalf("error body = %s", response.Body.String())
	}
}

func TestMCPAuditLogsRouteRequiresAdmin(t *testing.T) {
	setupMCPAuditTestDB(t)
	authHandler := auth.NewAuthHandler()

	injectUser := func(user model.User) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Set("user", user)
			c.Next()
		}
	}

	adminUser := model.User{
		Username: "root",
		Roles:    []common.Role{{Name: model.DefaultAdminRole.Name}},
	}
	viewerUser := model.User{
		Username: "eve",
		Roles:    []common.Role{{Name: "viewer"}},
	}

	t.Run("admin reaches the handler", func(t *testing.T) {
		router := gin.New()
		router.GET("/mcp-audit-logs", injectUser(adminUser), authHandler.RequireAdmin(), ListMCPAuditLogs)
		response := performMCPAuditRequest(router, "/mcp-audit-logs")
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
		}
		body := decodeMCPAuditList(t, response)
		if body.Page != 1 || body.PageSize != 20 || body.Total != 0 || len(body.Data) != 0 {
			t.Fatalf("empty list response = %#v", body)
		}
	})

	t.Run("non-admin gets 403", func(t *testing.T) {
		router := gin.New()
		router.GET("/mcp-audit-logs", injectUser(viewerUser), authHandler.RequireAdmin(), ListMCPAuditLogs)
		response := performMCPAuditRequest(router, "/mcp-audit-logs")
		if response.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
		}
	})

	t.Run("unauthenticated gets 401", func(t *testing.T) {
		router := gin.New()
		router.GET("/mcp-audit-logs", authHandler.RequireAdmin(), ListMCPAuditLogs)
		response := performMCPAuditRequest(router, "/mcp-audit-logs")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusUnauthorized, response.Body.String())
		}
	})
}
