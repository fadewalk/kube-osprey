package middleware

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/common"
	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/fadewalk/kube-osprey/pkg/rbac"
	"github.com/gin-gonic/gin"
)

// nonResourceRoutePolicy declares how the RBAC middleware treats a
// cluster-scoped route that does not map to a Kubernetes resource URL
// (everything registered in routes.go registerClusterProtectedRoutes outside
// resources.RegisterRoutes).
type nonResourceRoutePolicy int

const (
	// policyClusterAccess requires cluster-level access (rbac.CanAccessCluster).
	// Used for routes exposing cluster-wide data whose handlers only re-check
	// cluster access.
	policyClusterAccess nonResourceRoutePolicy = iota

	// policyHandlerEnforced lets the request through so the handler applies its
	// own finer-grained RBAC check; requiring blanket cluster access here would
	// tighten the effective policy and break namespace- or resource-scoped
	// users. Every rule with this policy documents the handler's check in
	// reason.
	policyHandlerEnforced
)

// nonResourceRoute is one entry of the declarative policy table. path is
// matched against the gin route template (c.FullPath()) with common.Base, the
// /api/v1 prefix and the /_clusters/:cluster prefix removed, so one entry
// covers both /api/v1/<path> and /api/v1/_clusters/<cluster>/<path>.
type nonResourceRoute struct {
	path   string
	prefix bool
	policy nonResourceRoutePolicy
	reason string // mandatory for policyHandlerEnforced entries
}

// nonResourceRoutePolicies declares the upfront RBAC policy for every
// non-resource route registered by registerClusterProtectedRoutes. Resource
// routes (resources.RegisterRoutes, /topology) are intentionally absent: they
// keep flowing through the resource check below, and any route missing from
// this table fails closed there.
var nonResourceRoutePolicies = []nonResourceRoute{
	// Cluster-wide read views; handlers re-check rbac.CanAccessCluster.
	{path: "/overview", policy: policyClusterAccess},
	{path: "/health-report", policy: policyClusterAccess},
	{path: "/prometheus/resource-usage-history", policy: policyClusterAccess},
	{path: "/gpu/", prefix: true, policy: policyClusterAccess},

	// Raw Prometheus queries require an explicit get grant on the "prometheus"
	// pseudo-resource in _all namespaces (metrics/query.go) — finer than
	// cluster access.
	{path: "/prometheus/query", policy: policyHandlerEnforced,
		reason: "handler requires CanAccessAllNamespaces(prometheus, get)"},
	{path: "/prometheus/query_range", policy: policyHandlerEnforced,
		reason: "handler requires CanAccessAllNamespaces(prometheus, get)"},
	// Per-object metrics; handlers require get on the pod / PVC in the URL namespace.
	{path: "/prometheus/pods/", prefix: true, policy: policyHandlerEnforced,
		reason: "handler requires get on pods in the URL namespace"},
	{path: "/prometheus/pvcs/", prefix: true, policy: policyHandlerEnforced,
		reason: "handler requires get on persistentvolumeclaims in the URL namespace"},
	// Alertmanager views; handlers require get/create/delete on the
	// "alertmanager" pseudo-resource in _all namespaces.
	{path: "/alertmanager/", prefix: true, policy: policyHandlerEnforced,
		reason: "handler requires CanAccessAllNamespaces(alertmanager, verb)"},

	// WebSocket sessions; handlers enforce per-target RBAC during upgrade.
	{path: "/logs/:namespace/:podName/ws", policy: policyHandlerEnforced,
		reason: "handler requires log on pods in the URL namespace"},
	{path: "/terminal/:namespace/:podName/ws", policy: policyHandlerEnforced,
		reason: "handler requires exec on pods in the URL namespace"},
	{path: "/node-terminal/:nodeName/ws", policy: policyHandlerEnforced,
		reason: "handler requires exec on nodes plus the admin role"},
	{path: "/kubectl-terminal/ws", policy: policyHandlerEnforced,
		reason: "handler requires the admin role"},

	// Search filters every result by cluster access and per-resource
	// namespace/verb permissions, so no blanket cluster grant is required.
	{path: "/search", policy: policyHandlerEnforced,
		reason: "handler filters results by CanAccessCluster and per-namespace CanAccess"},

	// Mutations re-check per-resource verb permissions in the target namespace.
	{path: "/resources/apply", policy: policyHandlerEnforced,
		reason: "handler requires create/update on the applied resource"},
	{path: "/resources/resolve", policy: policyHandlerEnforced,
		reason: "handler requires get on the resolved resource"},
	{path: "/workload-ops/", prefix: true, policy: policyHandlerEnforced,
		reason: "handler requires update on the workload kind in the URL namespace"},
	{path: "/namespaces/:namespace/:kind/:name/proxy/", prefix: true, policy: policyHandlerEnforced,
		reason: "handler restricts kind to pods/services and requires get in the URL namespace"},

	// AI chat authorizes every tool call through the RBAC tool allowlist.
	{path: "/ai/chat", policy: policyHandlerEnforced,
		reason: "handler checks rbac.CanAccess per tool call"},
	{path: "/ai/continue", policy: policyHandlerEnforced,
		reason: "handler checks rbac.CanAccess per tool call"},

	// Catalog endpoints without cluster data: static template rows, image tags
	// from external registries (registry address allowlist enforced) and chart
	// catalogs from admin-managed repositories.
	{path: "/templates", policy: policyHandlerEnforced,
		reason: "static template catalog, no cluster data"},
	{path: "/image/tags", policy: policyHandlerEnforced,
		reason: "registry lookup with blocked-address guard, no cluster data"},
	{path: "/charts/", prefix: true, policy: policyHandlerEnforced,
		reason: "chart catalog from admin-managed repositories, no cluster data"},
}

// matchNonResourceRoute returns the policy declared for a route template.
// Matching always uses c.FullPath(), never the raw request URL, so encoded
// path segments cannot select a policy the registered route does not have.
func matchNonResourceRoute(fullPath string) (nonResourceRoute, bool) {
	key := fullPath
	if common.Base != "" {
		key = strings.TrimPrefix(key, common.Base)
	}
	key = strings.TrimPrefix(key, "/api/v1")
	key = strings.TrimPrefix(key, "/_clusters/:cluster")
	if key == "" {
		return nonResourceRoute{}, false
	}
	for _, route := range nonResourceRoutePolicies {
		if route.prefix {
			if strings.HasPrefix(key, route.path) {
				return route, true
			}
		} else if key == route.path {
			return route, true
		}
	}
	return nonResourceRoute{}, false
}

func RBACMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := c.MustGet("user").(model.User)
		cs := c.MustGet("cluster").(*cluster.ClientSet)

		// Declarative policy for non-resource routes; unmatched paths fall
		// through to the resource check below, which rejects URLs that do not
		// parse as resource requests.
		if rule, ok := matchNonResourceRoute(c.FullPath()); ok {
			if rule.policy == policyClusterAccess && !rbac.CanAccessCluster(user, cs.Name) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Access denied"})
				return
			}
			c.Next()
			return
		}

		verbs := method2verb(c.Request.Method)
		path := c.Request.URL.EscapedPath()
		ns, resource := url2namespaceresource(path)
		if ns == "" || resource == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Invalid resource URL"})
			return
		}
		if verbs == string(common.VerbGet) && resource == string(common.Events) &&
			strings.HasSuffix(c.FullPath(), "/events/resources") {
			ns = c.Query("namespace")
			if ns == "" {
				ns = common.AllNamespaces
			}
			targetResource := c.Query("resource")
			targetMeta := common.LookupResource(targetResource)
			if targetMeta != nil && targetMeta.ClusterScoped {
				ns = common.AllNamespaces
			}
			if targetMeta == nil && rbac.HasResourcePermission(user, resource, verbs, cs.Name) {
				c.Next()
				return
			}
			if rbac.CanAccess(user, resource, verbs, cs.Name, ns) {
				c.Next()
				return
			}
			c.AbortWithStatusJSON(http.StatusForbidden,
				gin.H{"error": rbac.NoAccess(user.Key(), verbs, resource, ns, cs.Name)})
			return
		}
		if resource == string(common.Namespaces) && verbs == "get" {
			name := c.Param("name")
			if name == "" && rbac.CanAccessCluster(user, cs.Name) {
				// if user has cluster access, allow access to list namespaces resource
				// don't worry about security here, we will filter namespaces in the list namespace handler
				// this is just to allow users to list namespaces they have access to
				c.Next()
				return
			}
			if name != "" && rbac.CanAccessNamespace(user, cs.Name, name) {
				c.Next()
				return
			}
		}

		// Cross-namespace LIST / WATCH passthrough.
		//
		// When a user selects multiple namespaces the frontend collapses the
		// selection into a single "_all" request (see use-resource-table-state).
		// The same happens for the "All Namespaces" view. The RBAC check below
		// would reject such requests unless one of the user's roles carried an
		// explicit "_all" / "*" namespace grant — which is not the case for
		// namespace-scoped roles, so multi-namespace listing (and the SSE pod
		// watch) returned 403 even though the user was permitted to access each
		// individual namespace.
		//
		// The list handlers and the pod watch handler filter every returned /
		// streamed item, so it is safe to let the request reach the handler as
		// long as:
		//   - it is a genuine LIST or the pods /_all/watch SSE sub-route (any
		//     other sub-route such as /:name, /describe, /history, /logs,
		//     /files, /related still requires an explicit _all/* grant);
		//   - known resources are namespace-scoped; dynamic CR LIST requests
		//     defer the scope check to the CR handler (known cluster-scoped
		//     resources keep requiring an _all/* namespace grant);
		//   - the user holds at least one role granting `verb` on this resource
		//     in this cluster (zero-permission users are still rejected).
		if verbs == "get" && ns == common.AllNamespaces {
			isList := isCrossNamespaceList(path)
			isWatch := resource == string(common.Pods) && isCrossNamespaceWatch(path)
			if meta := common.LookupResource(resource); (isList || isWatch) && (meta == nil || !meta.ClusterScoped) {
				if rbac.HasResourcePermission(user, resource, verbs, cs.Name) {
					c.Next()
					return
				}
			}
		}

		canAccess := rbac.CanAccess(user, resource, verbs, cs.Name, ns)
		if canAccess {
			c.Next()
		} else {
			c.AbortWithStatusJSON(http.StatusForbidden,
				gin.H{"error": rbac.NoAccess(user.Key(), verbs, resource, ns, cs.Name)})
		}
	}
}

func method2verb(method string) string {
	switch method {
	case http.MethodPost:
		return string(common.VerbCreate)
	case http.MethodPut, http.MethodPatch:
		return string(common.VerbUpdate)
	default:
		return strings.ToLower(method)
	}
}

// url2namespaceresource converts a URL path to a resource type.
// For example:
//
// - /api/v1/pods/default/pods => default, pods
// - /api/v1/pvs/_all/some-pv => _all, some-pv
// - /api/v1/pods/default => default, pods
// - /api/v1/pods => "", pods
func url2namespaceresource(path string) (namespace string, resource string) {
	if common.Base != "" {
		path = strings.TrimPrefix(path, common.Base)
	}
	// Split the URL into its components
	parts := strings.Split(path, "/")
	resourceIndex := 3
	if len(parts) > resourceIndex && parts[resourceIndex] == "_clusters" {
		resourceIndex += 2
	}
	if len(parts) <= resourceIndex {
		return
	}
	resource, err := url.PathUnescape(parts[resourceIndex])
	if err != nil {
		return "", ""
	}
	if len(parts) > resourceIndex+1 {
		namespace, err = url.PathUnescape(parts[resourceIndex+1])
		if err != nil {
			return "", ""
		}
	} else {
		namespace = common.AllNamespaces // All namespaces
	}
	return
}

// isCrossNamespaceList reports whether the URL denotes a genuine cross-namespace
// LIST request (i.e. no :name and no sub-route such as /describe, /history,
// /logs, /files, /related). It mirrors the path parsing in
// url2namespaceresource, so callers must first confirm ns == common.AllNamespaces.
//
// Accepted forms (after common.Base is stripped):
//
//	/<group>/<ver>/<res>
//	/<group>/<ver>/<res>/_all
//	/<group>/<ver>/_clusters/<cluster>/<res>
//	/<group>/<ver>/_clusters/<cluster>/<res>/_all
//
// Anything longer is a single-resource GET or a sub-route (other than /watch,
// which is handled by isCrossNamespaceWatch) and is NOT a list.
func isCrossNamespaceList(path string) bool {
	if common.Base != "" {
		path = strings.TrimPrefix(path, common.Base)
	}
	parts := strings.Split(path, "/")
	resourceIndex := 3
	if len(parts) > resourceIndex && parts[resourceIndex] == "_clusters" {
		resourceIndex += 2
	}
	if len(parts) == resourceIndex+1 {
		return true
	}
	return len(parts) == resourceIndex+2 && parts[resourceIndex+1] == common.AllNamespaces
}

// isCrossNamespaceWatch reports whether the URL denotes the cross-namespace
// SSE watch sub-route. Only the pods resource currently registers a watch
// handler (see PodHandler.registerCustomRoutes); callers must restrict the
// passthrough to that resource.
//
// Accepted form (after common.Base is stripped):
//
//	/<group>/<ver>/<res>/_all/watch
//	/<group>/<ver>/_clusters/<cluster>/<res>/_all/watch
//
// IMPORTANT: any watch handler matched by this route MUST filter every streamed
// event through the full rbac.CanAccess check when ns == _all. The middleware
// only checks that the user holds a get permission on the resource; per-object
// filtering is the handler's responsibility (see PodHandler.Watch).
func isCrossNamespaceWatch(path string) bool {
	if common.Base != "" {
		path = strings.TrimPrefix(path, common.Base)
	}
	parts := strings.Split(path, "/")
	resourceIndex := 3
	if len(parts) > resourceIndex && parts[resourceIndex] == "_clusters" {
		resourceIndex += 2
	}
	return len(parts) == resourceIndex+3 &&
		parts[resourceIndex+1] == common.AllNamespaces &&
		parts[resourceIndex+2] == "watch"
}
