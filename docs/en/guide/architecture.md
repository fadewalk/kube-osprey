---
pageClass: arch-page
outline: [2, 3]
---

# Architecture

KubeOsprey ships as a single Go binary that embeds the React frontend. This page starts from the system overview and then walks through requests and identity, cluster access, resource operations, AI and change governance, notifications and plugins, and finally metrics and the build.

Every diagram is an interactive Archify view: it plays the data-flow motion by default and supports wheel zoom, drag pan, and double-click drilling. Use the toolbar above each diagram to pause the motion, expand it in-page, or open it in a new tab. Components in the overview carry drilldown passports, so a double-click opens the matching module diagram.

<div class="arch-summary">
  <div><strong>17</strong><span>interactive diagrams</span></div>
  <div><strong>19</strong><span>overview components</span></div>
  <div><strong>25</strong><span>relationships</span></div>
  <div><strong>4</strong><span>guided views</span></div>
</div>

<p class="arch-map__eyebrow">Architecture map · 6 groups / 17 diagrams</p>

<nav class="arch-map" aria-label="Architecture diagram index">
  <div class="arch-map__card">
    <span class="arch-map__no">01 / SYSTEM</span>
    <a class="arch-map__title" href="#system-architecture">System overview</a>
    <p>Component boundaries, the request path, and four guided views for a shared mental model.</p>
    <div class="arch-map__links"><a href="#system-architecture">Overview</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">02 / REQUEST</span>
    <a class="arch-map__title" href="#resource-api-request-lifecycle">Request and identity</a>
    <p>How one call passes authentication, cache lookup, RBAC, and silent refresh.</p>
    <div class="arch-map__links"><a href="#resource-api-request-lifecycle">Request lifecycle</a><a href="#authentication-and-authorization">Auth and RBAC</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">03 / CLUSTER</span>
    <a class="arch-map__title" href="#cluster-client-sync-lifecycle">Clusters and resources</a>
    <p>Direct and agent tunnels, resource sync, writes, batch tasks, and history.</p>
    <div class="arch-map__links"><a href="#cluster-client-sync-lifecycle">Cluster sync</a><a href="#cluster-agent-registration-and-reverse-tunnel">cluster-agent</a><a href="#resource-sync-search-and-topology">Resource sync</a><a href="#resource-writes-batch-operations-and-history">Resource writes</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">04 / OPERATE</span>
    <a class="arch-map__title" href="#log-center-web-terminal-and-proxy">Operations and delivery</a>
    <p>Logs, web terminal, Helm, and health checks for everyday operations.</p>
    <div class="arch-map__links"><a href="#log-center-web-terminal-and-proxy">Logs and terminal</a><a href="#helm-management-and-auto-upgrade">Helm</a><a href="#cluster-health-diagnostics">Health</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">05 / GOVERN</span>
    <a class="arch-map__title" href="#ai-session-and-tool-calls">AI and governance</a>
    <p>Tool-call permission boundaries, MCP access, and the approval gate for writes.</p>
    <div class="arch-map__links"><a href="#ai-session-and-tool-calls">AI tool calls</a><a href="#mcp-client-access">MCP</a><a href="#change-plan-approval-lifecycle">Change plans</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">06 / PLATFORM</span>
    <a class="arch-map__title" href="#alert-collection-and-notification-delivery">Platform and runtime</a>
    <p>Alert delivery, plugin runtime, metrics, and the build pipeline.</p>
    <div class="arch-map__links"><a href="#alert-collection-and-notification-delivery">Alerts</a><a href="#plugin-installation-and-frontend-runtime">Plugins</a><a href="#monitoring-metrics-data-flow">Metrics</a><a href="#build-and-delivery-pipeline">Build</a></div>
  </div>
</nav>

## Part I · System and requests {#part-system}

Build the system model first, then follow one request through authentication and RBAC.

### System architecture

The browser loads the embedded React SPA, while external MCP clients (Claude Code, Cursor, and others) connect through `/api/v1/mcp`; both share the same `/api/v1` entry point and authentication. Requests pass through `RequireAuth` and the RBAC middleware, then fan out to resources and operations, the AI assistant, change governance, observability and caching, the plugin runtime, the task scheduler, notifications, and operation audit.

All cluster access goes through the `ClusterManager`, which keeps a `ClientSet` per cluster, either direct (in-cluster or kubeconfig) or through a [cluster agent](./cluster-agent) reverse tunnel. Metrics queries are routed to the cluster's Prometheus; informer snapshots land in the store so lists, global search, and topology queries can read the cache; AI and MCP tool calls reuse the calling user's own RBAC permissions, and writes wait in a change plan for approval.

<DiagramFrame src="/diagrams/en/kube-osprey-architecture.html" title="KubeOsprey system architecture" :height="540" />

The overview now covers 19 components and 25 relationships, with four guided views: request path, AI and change governance, clusters and observability, and platform and notifications.

### Resource API request lifecycle

A list request such as `GET /api/v1/pods?namespace=_all` authenticates with the `auth_token` cookie or an API key, loads the user and role bindings through a cached lookup, and is checked against the resource verb before the handler runs. Reads are served from the informer cache first and fall back to the Kubernetes API on a miss. When a JWT expires, the frontend silently calls `POST /api/auth/refresh` and retries the original request.

<DiagramFrame src="/diagrams/en/kube-osprey-request-sequence.html" title="Resource API request lifecycle" :height="520" />

The JWT itself lives for 24 hours and the cookie for 48, which is the window in which a silent refresh can succeed. API key format and refresh behavior are documented under [Authentication](/en/api/authentication).

### Authentication and authorization

`RequireAuth` accepts three identity sources: the JWT cookie, an `Authorization: Bearer` API key, and a cluster agent registration credential. Authentication answers "who"; `pkg/rbac` answers "what may they do" by combining user, role, resource verb, and cluster scope before the handler runs. OIDC login, first-admin bootstrap, and API key rotation all feed the same user model, so there is no bypass path.

<DiagramFrame src="/diagrams/en/kube-osprey-auth.html" title="Authentication, identity, and authorization" :height="540" />

The key boundary: KubeOsprey's role model is independent of Kubernetes RBAC, and AI or MCP never borrow a service account. Every tool call is checked again against the calling user's current permissions.

## Part II · Clusters and resources {#part-cluster}

From cluster access to resource reads and writes, follow how data enters KubeOsprey.

### Cluster client sync lifecycle

The `ClusterManager` reconciles every cluster record once a minute and whenever `TriggerClusterSync` is called after a change. For each cluster it builds a `ClientSet` from the configured credential source, picks the access mode, and discovers a Prometheus URL when one is available. A failed build is recoverable and is retried on the next round; deleting or disabling a cluster removes its client.

<DiagramFrame src="/diagrams/en/kube-osprey-cluster-sync.html" title="Cluster client sync lifecycle" :height="520" />

### cluster-agent registration and reverse tunnel

For clusters that the server cannot reach directly, an administrator adds the cluster in agent mode and KubeOsprey generates a manifest with a permission profile (`readOnly`, `operator`, or `custom`). The agent is the same binary run as a subcommand. On startup it registers with NaCl-box-encrypted credentials, the server verifies the registration token against the stored hash, and a `remotedialer` WebSocket becomes the reverse tunnel through which the `ClientSet` dials the cluster's API.

<DiagramFrame src="/diagrams/en/kube-osprey-cluster-agent.html" title="cluster-agent registration and reverse tunnel" :height="540" />

Setup steps and permission profiles are covered in [KubeOsprey Cluster Agent](./cluster-agent).

### Resource sync, search, and topology

`syncengine` creates reflectors only for supported resource kinds; sync is off by default and enabled per kind. Lists, detail, global search, and topology read the `sync_objects` snapshot first; uncovered kinds or live label queries fall back to the Kubernetes API. Secret content never enters the snapshot, only metadata. Topology joins workloads, Services, Ingresses, and storage by namespace at query time, while search groups results by kind and namespace.

<DiagramFrame src="/diagrams/en/kube-osprey-resource-sync.html" title="Resource sync, search, and topology" :height="520" />

The cache is not a strongly consistent copy: sync lag, uncovered kinds, and live label queries all take the fallback path. When a page disagrees with the cluster, first check whether that resource kind has sync enabled.

### Resource writes, batch operations, and history

Write requests pass RBAC and enter the resource handler, which dispatches `create`, `update`, `patch`, and `delete` through the `ClusterManager`'s `ClientSet` to the target cluster. Batch operations split multiple targets into per-item tasks and record each success or failure; before deleting, KubeOsprey captures an object snapshot and writes it to resource history for comparison and rollback reference. Namespace deletion, node cordon/drain, and other high-risk actions have separate confirmation and protection logic.

<DiagramFrame src="/diagrams/en/kube-osprey-resource-write.html" title="Resource writes, batch operations, and history" :height="760" />

## Part III · Operations and delivery {#part-operate}

Logs, terminal, Helm, and health checks cover the most frequent operational actions.

### Log Center, web terminal, and proxy

Log Center streams logs per Pod and container with keyword filtering, time ranges, and download; the web terminal forwards stdin/stdout between the browser and kubelet over the `exec` subprotocol and is gated by `pods/exec` RBAC. When a cluster is not directly reachable, both paths reuse the `ClusterManager` dialer and reach the API Server through the cluster-agent tunnel.

<DiagramFrame src="/diagrams/en/kube-osprey-logs-terminal.html" title="Log Center, web terminal, and proxy" :height="500" />

Terminal sessions are audited; log streams are not persisted and end when the page closes. In production, pair this with operation audit to answer who ran which command and when.

### Helm management and auto-upgrade

The Helm page reads releases, revision history, and values, and supports install, upgrade, rollback, and uninstall. Auto-upgrade is owned by `pkg/scheduler`: it scans enabled tasks every minute and uses a 10-minute lock so replicas do not run the same task twice. The task type is `helm_release_auto_upgrade`; it only moves to higher versions and can roll back on failure. Release history is stored both in the Kubernetes Secret and in KubeOsprey's own history table.

<DiagramFrame src="/diagrams/en/kube-osprey-helm.html" title="Helm management and auto-upgrade" :height="660" />

### Cluster health diagnostics

Health diagnostics uses `errgroup` to check nodes, Pods, PVCs, and the control plane in parallel; Prometheus Top queries have a 15-second timeout. Each check has a stable ID and the frontend localizes its text. `critical` and `warning` deduct weighted points, producing a cluster health score with expandable findings. Diagnostics are read-only and never mutate the cluster.

<DiagramFrame src="/diagrams/en/kube-osprey-health.html" title="Cluster health diagnostics" :height="560" />

## Part IV · AI and governance {#part-govern}

Permission boundaries for AI and MCP, plus the approval gate for every write.

### AI session and tool calls

The [AI Assistant](./ai-assistant) opens an SSE stream with `POST /api/v1/ai/chat` and runs an agent loop against the configured LLM provider. Each tool call the model proposes goes through `AuthorizeToolForUser`, which maps it onto the requesting user's own RBAC permissions, so the assistant can never do more than the person using it. Read tools execute directly and redact results; write tools no longer land directly, but become change plans that a human approves in Change Center.

<DiagramFrame src="/diagrams/en/kube-osprey-ai-toolcall.html" title="AI assistant and change governance" :height="540" />

### MCP client access

The MCP endpoint is off by default. When enabled, external clients connect through `/api/v1/mcp` over Streamable HTTP, reuse the KubeOsprey session, and are rate-limited per user with a sliding window (60 requests/min by default). The tool surface has two groups: read tools cover resources, workloads, events, logs, node/Pod metrics, and Prometheus queries; plan tools cover create, append, finalize, status, and apply. MCP has no direct write tool, and `apply_change_plan` must carry the one-time `approval_token` returned when the plan was created.

<DiagramFrame src="/diagrams/en/kube-osprey-mcp.html" title="MCP client access and tool calls" :height="500" />

### Change plan approval lifecycle

A change plan separates "what should happen" from "may it run". A plan moves from `CREATED` to `PENDING` and waits for someone with approval permission; the creator cannot approve their own plan. Once approved it enters `APPLYING` and runs steps in order, storing a before-snapshot for each step. All steps succeeding yields `APPLIED`, a failure yields `FAILED`, and the remaining steps are marked `SKIPPED`. `PENDING` expires after 30 minutes by default. Rollback restores snapshots in reverse, moving through `ROLLING_BACK` to `ROLLED_BACK` or `ROLLBACK_FAILED`. Apply uses a one-time token consumed in the same transaction as the state CAS, preventing double execution.

<DiagramFrame src="/diagrams/en/kube-osprey-changeplan.html" title="Change plan approval lifecycle" :height="520" />

State machine, approval rules, and rollback semantics are detailed in [Change Plans](./change-plans).

## Part V · Platform and runtime {#part-platform}

Notifications, plugins, metrics, and the build pipeline form the platform runtime surface.

### Alert collection and notification delivery

`notifypoller` polls every minute. The first poll only warms up, so existing alerts are not all sent at once; the event window is 5 minutes and the fingerprint TTL is 24 hours, so the same fingerprint notifies only once per window. Alerts with no subscribers are skipped. Channels include DingTalk, WeCom, Feishu, Slack, and generic webhooks; delivery results are written back to the channel and failures can be retried by policy.

<DiagramFrame src="/diagrams/en/kube-osprey-notification.html" title="Alert collection and notification delivery" :height="760" />

Configuration and channel templates are in [Alert Center](./alert-center).

### Plugin installation and frontend runtime

Plugins support three sources: `tar.gz` upload, Catalog, and npm. The server limits packages to 50 MiB, extracted content to 200 MiB, at most 10,000 entries, and manifests to 1 MiB; SDK must be `>=0.0.6`. After installation the frontend loads plugins through Module Federation with the host name fixed to `kite`; plugins can register pages, navigation items, and settings panels, while the backend mounts APIs and permissions declared in the manifest.

<DiagramFrame src="/diagrams/en/kube-osprey-plugins.html" title="Plugin installation and frontend runtime" :height="560" />

Plugin development and manifest fields are covered in [Plugin System](/en/plugins/).

### Monitoring metrics data flow

Metrics for the [Monitoring](./monitoring) views come from the cluster's Prometheus, which KubeOsprey discovers automatically or takes from [Prometheus Setup](/en/config/prometheus-setup). Queries are routed per cluster: in-cluster URLs go through the Kubernetes API proxy, agent-mode clusters dial through the tunnel, and everything else connects directly. `pkg/prometheus` issues `Query` and `QueryRange` calls, `pkg/metrics` exposes them under `/api/v1/prometheus/*` with RBAC filtering, and live Pod metrics fall back to `metrics-server` when Prometheus is unavailable.

<DiagramFrame src="/diagrams/en/kube-osprey-metrics-dataflow.html" title="Monitoring metrics data flow" :height="470" />

### Build and delivery pipeline

`make build` runs `pnpm build` in `ui/`, which emits the Vite bundle into `static/`; `static.go` embeds that directory with `//go:embed` and `go build` produces the `kube-osprey` binary with `CGO_ENABLED=0`, `-trimpath`, and version information injected via `ldflags`. The same binary is packaged as the container image and deployed by the Helm chart. `make dev` builds the backend, runs it in the background with `-v=5`, and starts the Vite dev server, which proxies `/api` to it with hot reload.

<DiagramFrame src="/diagrams/en/kube-osprey-build-pipeline.html" title="Build and delivery pipeline" :height="460" />

See [Getting Started](./installation) for the Helm installation path.

### Diagram and source index {#diagram-index}

<div class="arch-source-table">

| Diagram | Focus | Main source entry |
| --- | --- | --- |
| System architecture | Component boundaries, request path, AI and governance, platform | `routes.go`, `pkg/cluster`, `pkg/ai` |
| Resource API request lifecycle | Auth, RBAC, cache read, fallback | `routes.go`, `pkg/rbac`, `pkg/syncengine` |
| Authentication and authorization | JWT / API key / agent credential, role bindings | `pkg/auth`, `pkg/rbac` |
| Cluster client sync lifecycle | Per-minute reconcile, access modes, Prometheus discovery | `pkg/cluster` |
| cluster-agent registration and tunnel | Registration, NaCl-box, remotedialer | `pkg/cluster/agent`, `cmd` |
| Resource sync, search, and topology | Reflectors, `sync_objects`, fallback, topology | `pkg/syncengine` |
| Resource writes, batch operations, and history | Write verbs, batch tasks, snapshots and history | `pkg/resources`, `pkg/history` |
| Log Center, web terminal, and proxy | Log streams, exec, tunnel dialing | `pkg/logs`, `pkg/terminal` |
| Helm management and auto-upgrade | Release actions, scheduler lock, upgrade/rollback | `pkg/helm`, `pkg/scheduler` |
| Cluster health diagnostics | Parallel checks, scoring, Prometheus Top | `pkg/health` |
| AI assistant and change governance | Agent loop, tool authorization, plan gate | `pkg/ai`, `pkg/changeplan` |
| MCP client access | Handshake, rate limit, tool surface, one-time token | `pkg/mcpserver`, `routes.go` |
| Change plan approval lifecycle | State machine, approval, apply, rollback | `pkg/changeplan` |
| Alert collection and notification delivery | Polling, fingerprints, channel delivery | `pkg/notify` |
| Plugin installation and frontend runtime | Three sources, package limits, Module Federation | `pkg/plugins`, `ui/src/plugins` |
| Monitoring metrics data flow | Prometheus routing, queries, fallback | `pkg/prometheus`, `pkg/metrics` |
| Build and delivery pipeline | Frontend build, embed, image and Helm | `Makefile`, `static.go`, `Dockerfile` |

Each diagram is generated from a spec in [`docs/diagrams/`](https://github.com/fadewalk/kube-osprey/tree/main/docs/diagrams) with [Archify](https://github.com/tt-a1i/archify). When the code structure changes, edit the spec and regenerate the HTML; the README in that directory lists the commands and quality gates.

</div>
