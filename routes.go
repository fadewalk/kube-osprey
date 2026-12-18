package main

import (
	"net/http"

	"github.com/fadewalk/kube-osprey/pkg/ai"
	"github.com/fadewalk/kube-osprey/pkg/apikeys"
	"github.com/fadewalk/kube-osprey/pkg/audit"
	"github.com/fadewalk/kube-osprey/pkg/auth"
	"github.com/fadewalk/kube-osprey/pkg/changeplan"
	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/gpu"
	"github.com/fadewalk/kube-osprey/pkg/helm"
	"github.com/fadewalk/kube-osprey/pkg/images"
	"github.com/fadewalk/kube-osprey/pkg/mcpserver"
	"github.com/fadewalk/kube-osprey/pkg/metrics"
	"github.com/fadewalk/kube-osprey/pkg/middleware"
	"github.com/fadewalk/kube-osprey/pkg/nodepools"
	"github.com/fadewalk/kube-osprey/pkg/notify"
	"github.com/fadewalk/kube-osprey/pkg/plugins"
	"github.com/fadewalk/kube-osprey/pkg/proxy"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/fadewalk/kube-osprey/pkg/resources"
	"github.com/fadewalk/kube-osprey/pkg/search"
	"github.com/fadewalk/kube-osprey/pkg/settings"
	"github.com/fadewalk/kube-osprey/pkg/syncengine"
	"github.com/fadewalk/kube-osprey/pkg/system"
	"github.com/fadewalk/kube-osprey/pkg/templates"
	"github.com/fadewalk/kube-osprey/pkg/terminal"
	"github.com/fadewalk/kube-osprey/pkg/users"
	"github.com/fadewalk/kube-osprey/pkg/version"
	"github.com/gin-gonic/gin"
	promclient "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
)

func setupAPIRouter(r *gin.RouterGroup, cm *cluster.ClusterManager) {
	authHandler := auth.NewAuthHandler()
	helmChartsHandler := helm.NewHelmChartHandler()

	registerBaseRoutes(r)
	r.GET("/plugin-assets/:id/:version/:digest/*path", plugins.ServeAsset)
	r.HEAD("/plugin-assets/:id/:version/:digest/*path", plugins.ServeAsset)
	r.GET("/api/v1/bootstrap", authHandler.Bootstrap)
	r.GET("/api/v1/cluster-agent/connect", cm.ConnectClusterAgent)
	r.POST("/api/v1/cluster-agent/register", cm.RegisterClusterAgent)
	r.GET("/api/v1/cluster-agent/manifest", cm.GetClusterAgentManifest)
	registerAuthRoutes(r, authHandler)
	registerUserRoutes(r, authHandler)
	registerAdminRoutes(r, authHandler, cm, helmChartsHandler)
	registerProtectedRoutes(r, authHandler, cm, helmChartsHandler)
}

func registerBaseRoutes(r *gin.RouterGroup) {
	r.GET("/metrics", gin.WrapH(promhttp.HandlerFor(promclient.Gatherers{
		promclient.DefaultGatherer,
		ctrlmetrics.Registry,
	}, promhttp.HandlerOpts{})))
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/readyz", func(c *gin.Context) {
		if !appReady.Load() {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not ready"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	r.GET("/api/v1/version", version.GetVersion)
}

func registerAuthRoutes(r *gin.RouterGroup, authHandler *auth.AuthHandler) {
	authGroup := r.Group("/api/auth")
	authGroup.POST("/setup/create_super_user", authHandler.CreateSuperUser)
	authGroup.POST("/login/password", authHandler.PasswordLogin)
	authGroup.POST("/login/ldap", authHandler.LDAPLogin)
	authGroup.POST("/passkey/login/begin", authHandler.PasskeyLoginBegin)
	authGroup.POST("/passkey/login/finish", authHandler.PasskeyLoginFinish)
	authGroup.GET("/login", authHandler.Login)
	authGroup.GET("/callback", authHandler.Callback)
	authGroup.POST("/logout", authHandler.Logout)
	authGroup.POST("/refresh", authHandler.RefreshToken)
	authGroup.GET("/user", authHandler.RequireAuth(), authHandler.GetUser)
}

func registerUserRoutes(r *gin.RouterGroup, authHandler *auth.AuthHandler) {
	userGroup := r.Group("/api/users")
	userGroup.Use(middleware.OperationAudit())
	userGroup.PUT("/me", authHandler.RequireAuth(), users.UpdateCurrentUser)
	userGroup.POST("/me/password", authHandler.RequireAuth(), users.ChangeCurrentUserPassword)
	userGroup.POST("/me/mfa/setup", authHandler.RequireAuth(), users.SetupCurrentUserMFA)
	userGroup.POST("/me/mfa/enable", authHandler.RequireAuth(), users.EnableCurrentUserMFA)
	userGroup.POST("/me/mfa/disable", authHandler.RequireAuth(), users.DisableCurrentUserMFA)
	userGroup.GET("/me/passkeys", authHandler.RequireAuth(), users.ListCurrentUserPasskeys)
	userGroup.POST("/me/passkeys/begin", authHandler.RequireAuth(), users.BeginCurrentUserPasskeyRegistration)
	userGroup.POST("/me/passkeys/finish", authHandler.RequireAuth(), users.FinishCurrentUserPasskeyRegistration)
	userGroup.DELETE("/me/passkeys/:id", authHandler.RequireAuth(), users.DeleteCurrentUserPasskey)
	userGroup.POST("/sidebar_preference", authHandler.RequireAuth(), users.UpdateSidebarPreference)
}

func registerAdminRoutes(r *gin.RouterGroup, authHandler *auth.AuthHandler, cm *cluster.ClusterManager, helmChartsHandler *helm.HelmChartHandler) {
	adminAPI := r.Group("/api/v1/admin")
	adminAPI.Use(authHandler.RequireAuth(), authHandler.RequireAdmin())
	adminAPI.Use(middleware.OperationAudit())

	adminAPI.GET("/audit-logs", audit.ListAuditLogs)
	adminAPI.GET("/mcp-audit-logs", mcpserver.ListMCPAuditLogs)
	adminAPI.GET("/operation-logs", audit.ListOperationLogs)
	adminAPI.GET("/plugins", plugins.ListInstalled)
	adminAPI.GET("/plugin-catalog", plugins.ListCatalog)
	adminAPI.GET("/plugin-catalog/readme", plugins.GetCatalogReadme)
	adminAPI.POST("/plugins", plugins.Install)
	adminAPI.PATCH("/plugins/:id", plugins.Update)
	adminAPI.DELETE("/plugins/:id", plugins.Delete)

	oauthProviderAPI := adminAPI.Group("/oauth-providers")
	oauthProviderAPI.GET("/", authHandler.ListOAuthProviders)
	oauthProviderAPI.POST("/", authHandler.CreateOAuthProvider)
	oauthProviderAPI.GET("/:id", authHandler.GetOAuthProvider)
	oauthProviderAPI.PUT("/:id", authHandler.UpdateOAuthProvider)
	oauthProviderAPI.DELETE("/:id", authHandler.DeleteOAuthProvider)

	ldapSettingAPI := adminAPI.Group("/ldap-setting")
	ldapSettingAPI.GET("/", authHandler.GetLDAPSetting)
	ldapSettingAPI.PUT("/", authHandler.UpdateLDAPSetting)

	clusterAPI := adminAPI.Group("/clusters")
	clusterAPI.GET("/", cm.GetClusterList)
	clusterAPI.POST("/", cm.CreateCluster)
	clusterAPI.POST("/import", cm.ImportClustersFromKubeconfig)
	clusterAPI.POST("/:id/token/rotate", cm.RotateClusterAgentToken)
	clusterAPI.POST("/:id/token/revoke", cm.RevokeClusterAgentToken)
	clusterAPI.PUT("/:id", cm.UpdateCluster)
	clusterAPI.DELETE("/:id", cm.DeleteCluster)

	rbacAPI := adminAPI.Group("/roles")
	rbacAPI.GET("/", rbac.ListRoles)
	rbacAPI.POST("/", rbac.CreateRole)
	rbacAPI.GET("/:id", rbac.GetRole)
	rbacAPI.PUT("/:id", rbac.UpdateRole)
	rbacAPI.DELETE("/:id", rbac.DeleteRole)
	rbacAPI.POST("/:id/assign", rbac.AssignRole)
	rbacAPI.DELETE("/:id/assign", rbac.UnassignRole)

	userAPI := adminAPI.Group("/users")
	userAPI.GET("/", users.ListUsers)
	userAPI.POST("/", users.CreatePasswordUser)
	userAPI.PUT("/:id", users.UpdateUser)
	userAPI.DELETE("/:id", users.DeleteUser)
	userAPI.POST("/:id/reset_password", users.ResetPassword)
	userAPI.POST("/:id/enable", users.SetUserEnabled)

	userGroupAPI := adminAPI.Group("/user-groups")
	userGroupAPI.GET("/", users.ListUserGroups)
	userGroupAPI.POST("/", users.CreateUserGroup)
	userGroupAPI.PUT("/:id", users.UpdateUserGroup)
	userGroupAPI.DELETE("/:id", users.DeleteUserGroup)
	userGroupAPI.POST("/:id/members", users.AddGroupMembers)
	userGroupAPI.DELETE("/:id/members/:memberId", users.RemoveGroupMember)
	adminAPI.POST("/sidebar_preference/global", users.UpdateGlobalSidebarPreference)
	adminAPI.DELETE("/sidebar_preference/global", users.ClearGlobalSidebarPreference)

	apiKeyAPI := adminAPI.Group("/apikeys")
	apiKeyAPI.GET("/", apikeys.ListAPIKeys)
	apiKeyAPI.POST("/", apikeys.CreateAPIKey)
	apiKeyAPI.DELETE("/:id", apikeys.DeleteAPIKey)

	generalSettingAPI := adminAPI.Group("/general-setting")
	generalSettingAPI.GET("/", settings.HandleGetGeneralSetting)
	generalSettingAPI.PUT("/", settings.HandleUpdateGeneralSetting)

	tokenAPI := adminAPI.Group("/auth-token")
	tokenAPI.GET("/", authHandler.GetTokenStatus)
	tokenAPI.POST("/rotate", authHandler.RotateJWTSecret)

	licenseAPI := adminAPI.Group("/license")
	licenseAPI.GET("/", system.GetLicense)
	licenseAPI.PUT("/", system.PutLicense)
	licenseAPI.DELETE("/", system.DeleteLicense)

	notify.RegisterAdminRoutes(adminAPI)

	adminAPI.GET("/sync-engine/status", syncengine.HandleStatus)
	adminAPI.POST("/sync-engine/restart-full-sync", syncengine.HandleRestartFullSync)

	templateAPI := adminAPI.Group("/templates")
	templateAPI.POST("/", templates.CreateTemplate)
	templateAPI.PUT("/:id", templates.UpdateTemplate)
	templateAPI.DELETE("/:id", templates.DeleteTemplate)

	helmChartsHandler.RegisterAdminRoutes(adminAPI)
}

func registerProtectedRoutes(r *gin.RouterGroup, authHandler *auth.AuthHandler, cm *cluster.ClusterManager, helmChartsHandler *helm.HelmChartHandler) {
	api := r.Group("/api/v1")
	api.Use(middleware.OperationAudit())
	api.GET("/clusters", authHandler.RequireAuth(), cm.GetClusters)
	multiClusterOverviewHandler := system.NewMultiClusterOverviewHandler(cm)
	api.GET("/clusters/overview", authHandler.RequireAuth(), multiClusterOverviewHandler.GetMultiClusterOverview)
	api.GET("/clusters/workloads", authHandler.RequireAuth(), multiClusterOverviewHandler.GetCrossClusterWorkloads)
	gpuFleetHandler := gpu.NewFleetHandler(cm)
	api.GET("/gpu/fleet", authHandler.RequireAuth(), gpuFleetHandler.GetFleet)
	searchHandler := search.NewSearchHandler(resources.SearchFuncs())
	searchHandler.SetClusterSnapshotter(cm)
	api.GET("/search/cross-cluster", authHandler.RequireAuth(), searchHandler.CrossClusterSearch)
	api.GET("/plugins", authHandler.RequireAuth(), plugins.ListActive)
	api.GET("/plugins/:id/settings", authHandler.RequireAuth(), plugins.GetSetting)
	api.PUT("/plugins/:id/settings", authHandler.RequireAuth(), authHandler.RequireAdmin(), plugins.UpdateSetting)

	mcpHandler := mcpserver.NewHandler(cm)
	api.GET("/mcp", authHandler.RequireAuth(), mcpHandler.GinHandler())
	api.POST("/mcp", authHandler.RequireAuth(), mcpHandler.GinHandler())
	api.DELETE("/mcp", authHandler.RequireAuth(), mcpHandler.GinHandler())

	changePlanService := changeplan.NewService(cm)
	changePlanAPI := api.Group("/change-plans")
	changePlanAPI.Use(authHandler.RequireAuth())
	changePlanAPI.GET("/", changePlanService.ListChangePlans)
	changePlanAPI.GET("/pending-count", changePlanService.PendingChangePlanCount)
	changePlanAPI.GET("/:id", changePlanService.GetChangePlan)
	changePlanAPI.POST("/", changePlanService.CreateChangePlan)
	changePlanAPI.POST("/:id/approve", changePlanService.ApproveChangePlan)
	changePlanAPI.POST("/:id/reject", changePlanService.RejectChangePlan)
	changePlanAPI.POST("/:id/rollback", changePlanService.RollbackChangePlan)

	helmReleaseHandler := resources.NewHelmReleaseHandler()
	webhookAPI := api.Group("/webhooks")
	webhookAPI.Use(authHandler.RequireAuth(), authHandler.RequireAdmin())
	webhookAPI.POST("/helm-upgrade", helmReleaseHandler.HelmUpgradeWebhook(cm))

	defaultAPI := api.Group("")
	defaultAPI.Use(authHandler.RequireAuth(), middleware.ClusterMiddleware(cm))

	// Node pools sit outside the RBACMiddleware guard: they are admin-only via
	// RequireAdmin and must be registered before registerClusterProtectedRoutes
	// installs the middleware on the shared group.
	nodePoolAPI := defaultAPI.Group("/node-pools")
	nodePoolAPI.Use(authHandler.RequireAdmin())
	nodePoolAPI.GET("/", nodepools.ListNodePools)
	nodePoolAPI.GET("/nodes", nodepools.AvailableNodes)
	nodePoolAPI.POST("/", nodepools.CreateNodePool)
	nodePoolAPI.PATCH("/:name", nodepools.UpdateNodePool)
	nodePoolAPI.DELETE("/:name", nodepools.DeleteNodePool)

	registerClusterProtectedRoutes(defaultAPI, helmChartsHandler, searchHandler)

	clusterAPI := api.Group("/_clusters/:cluster")
	clusterAPI.Use(authHandler.RequireAuth(), middleware.ClusterMiddleware(cm))
	registerClusterProtectedRoutes(clusterAPI, helmChartsHandler, searchHandler)
}

func registerClusterProtectedRoutes(api *gin.RouterGroup, helmChartsHandler *helm.HelmChartHandler, searchHandler *search.SearchHandler) {
	// Uniform upfront RBAC guard: resource URLs go through the resource check,
	// non-resource routes are matched against the declarative policy table in
	// pkg/middleware (nonResourceRoutePolicies). Handlers keep their own checks
	// as defense in depth.
	api.Use(middleware.RBACMiddleware())

	api.GET("/overview", system.GetOverview)
	api.GET("/health-report", system.GetHealthReport)

	// GPU accelerator views: card-level ownership, node health and queue
	// attribution. Handlers re-check cluster access behind the middleware.
	gpuHandler := gpu.NewHandler()
	api.GET("/gpu/overview", gpuHandler.GetOverview)
	api.GET("/gpu/nodes", gpuHandler.ListNodes)
	api.GET("/gpu/queue", gpuHandler.ListQueue)
	api.GET("/gpu/diagnosis", gpuHandler.GetDiagnosis)
	api.GET("/gpu/scheduling", gpuHandler.GetScheduling)
	api.GET("/gpu/finops", gpuHandler.GetFinOps)
	api.GET("/gpu/finops/export", gpuHandler.ExportFinOps)
	api.GET("/gpu/history", gpuHandler.GetHistory)

	metricsHandler := metrics.NewHandler()
	api.GET("/prometheus/query", metricsHandler.QueryPrometheus)
	api.GET("/prometheus/query_range", metricsHandler.QueryPrometheus)
	api.GET("/prometheus/resource-usage-history", metricsHandler.GetResourceUsageHistory)
	api.GET("/prometheus/pods/:namespace/:podName/metrics", metricsHandler.GetPodMetrics)
	api.GET("/prometheus/pvcs/:namespace/:pvcName/metrics", metricsHandler.GetPVCMetrics)

	alertManagerHandler := metrics.NewAlertManagerHandler()
	api.GET("/alertmanager/alerts", alertManagerHandler.ListAlerts)
	api.GET("/alertmanager/silences", alertManagerHandler.ListSilences)
	api.POST("/alertmanager/silences", alertManagerHandler.CreateSilence)
	api.DELETE("/alertmanager/silences/:silenceId", alertManagerHandler.DeleteSilence)
	api.GET("/alertmanager/status", alertManagerHandler.GetStatus)

	logsHandler := resources.NewLogsHandler()
	api.GET("/logs/:namespace/:podName/ws", logsHandler.HandleLogsWebSocket)

	terminalHandler := terminal.NewTerminalHandler()
	api.GET("/terminal/:namespace/:podName/ws", terminalHandler.HandleTerminalWebSocket)

	nodeTerminalHandler := terminal.NewNodeTerminalHandler()
	api.GET("/node-terminal/:nodeName/ws", nodeTerminalHandler.HandleNodeTerminalWebSocket)

	kubectlTerminalHandler := terminal.NewKubectlTerminalHandler()
	api.GET("/kubectl-terminal/ws", kubectlTerminalHandler.HandleKubectlTerminalWebSocket)

	api.GET("/search", searchHandler.GlobalSearch)

	resourceApplyHandler := resources.NewResourceApplyHandler()
	api.POST("/resources/apply", resourceApplyHandler.ApplyResource)
	api.GET("/resources/resolve", resources.ResolveResource)

	api.GET("/image/tags", images.GetImageTags)
	api.GET("/templates", templates.ListTemplates)

	helmChartsHandler.RegisterRoutes(api)

	proxyHandler := proxy.NewProxyHandler()
	proxyHandler.RegisterRoutes(api)

	api.POST("/ai/chat", ai.HandleChat)
	api.POST("/ai/continue", ai.HandleContinue)

	api.POST("/workload-ops/update-image", resources.UpdateWorkloadImage)
	api.POST("/workload-ops/restart", resources.RestartWorkload)

	resources.RegisterRoutes(api)
	api.GET("/topology", syncengine.HandleTopology)
}
