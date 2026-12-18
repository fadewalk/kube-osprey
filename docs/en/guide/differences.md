# Differences from Kite

KubeOsprey started as a fork of [Kite](https://github.com/kite-org/kite) and has since diverged. This page lays out what actually differs, so you can pick the right tool and, if you are migrating, find where a feature went.

## In one sentence

Kite is a general-purpose, deliberately restrained Kubernetes console. KubeOsprey keeps that foundation and layers on a **governance toolchain for operations teams** — change-plan approval, permission matrices, audit, node pools, offline licensing, a resource sync engine — and ships it with its own branding, packaging, and docs.

## Brand and engineering

| Item | Kite | KubeOsprey |
| --- | --- | --- |
| Project / binary | Kite | KubeOsprey |
| Go module | `github.com/kite-org/kite` | `github.com/fadewalk/kube-osprey` |
| Env var prefix | `KITE_*` | `KUBE_OSPREY_*` |
| Distribution | Docker Hub / upstream chart repo | GHCR (image + OCI chart) and GitHub Releases binaries |
| Version check | Upstream | This repository |
| Telemetry | Present | Removed |

The rename is complete: images, chart name, resource-name prefixes, UI copy, and npm plugin channel docs all follow it. When migrating from Kite, `KITE_*` variables must become `KUBE_OSPREY_*`. Legacy leftovers — the `kite-favorites` localStorage migration and the `kite.io/debug-container` annotation fallback — are removed as well; the frontend only recognizes the new prefix.

## Identity and permissions

Upstream ships basic RBAC mapping; KubeOsprey adds a full layer:

- **Local user groups** with expiring memberships
- **Expiring role assignments**, so temporary access revokes itself
- **Permission matrix editor** — tick resources × verbs instead of hand-writing YAML
- **Effective permission view** — see exactly what a given user can do
- **Forced password change** after account creation or an admin reset
- **Password policy**: expiry, complexity, reuse history
- **Signing key rotation** via `/api/v1/admin/auth-token/rotate`; old tokens stop working
- **Offline licensing** with `community` / `active` / `expiring` / `expired` states

On the audit side: HTTP operation audit, request IDs threaded through, configurable retention, and per-module skip lists.

## UI and information architecture

KubeOsprey puts the AI operations surface front and center, with the Kubernetes base one level below:

- **The default landing page is the AI SRE ops overview**: GPU compute health, an AI assistant entry point, pending change approvals, and common ops shortcuts on one screen; the original cluster overview lives at `/cluster-overview`
- **The first sidebar group focuses on AI SRE & Ops**: GPU monitoring, multi-cluster GPU fleet, log center, alert center, health diagnostics, change approvals, and PromQL; the classic K8s resource groups (workloads, networking, storage, configuration, security, cluster platform) follow as base groups
- **No Karmada read-only view and no bundled plugin projects**: cross-cluster orchestration and propagation stay with external control planes such as Karmada and GitOps; KubeOsprey only observes and gates changes. The GPU page is built-in, and the repository no longer ships plugin packages

## Cluster management

- **Node pools**: group nodes with the `kite.io/node-pool` label and schedule workloads per pool
- **Cluster Agent permission profiles**: `read-only` / `operator` / `admin` / `custom`, so private-network clusters can be locked down
- **Agent token lifecycle**: rotate and revoke endpoints; revoked sessions disconnect immediately
- **Fleet overview**: nodes, pods, and health scores for every cluster on one screen, with a Ready condition (reason, duration, unhealthy clusters first)
- **Cross-cluster search and workload distribution**: search across clusters with source-cluster badges; ready/desired replicas of the same Deployment / StatefulSet / DaemonSet side by side per cluster
- **Health diagnostics**: a battery of checks producing a 0–100 score plus a findings list
- **kubeconfig import wizard**: two steps, parse and preview before writing anything

## Workloads and operations

- **Batch operations**: scale, change images, or restart many workloads at once — all routed through change plans
- **Image version manager**: see which workloads use an image and what versions are available
- **Change-plan approval workbench**: batch review with conflict warnings, so risky changes stop relying on verbal agreement
- **CI webhook for Helm upgrades**, optionally gated behind change-plan approval
- **Pod condition timeline**: Ready / Scheduled / Initialized transitions plotted on a timeline
- **Terminal upgrades**: clipboard menu, shortcuts, auto-reconnect, and a configurable break-glass switch
- **Pod file browsing**: inspect directories and download files from inside a container (path-validated)
- **Exports**: single-object YAML, list CSV

## Observability

- **Resource sync engine**: mirrors common resources into the database so list pages stop hammering the API server
- **Topology**: beyond owner references, it draws selectors, ConfigMap/Secret references, and volume mounts
- **PromQL Explorer**: write queries and view charts in the browser
- **Monitoring coverage**: PVC usage, extended node and pod charts, custom time ranges
- **Alert Center**: AlertManager integration with silence creation and deletion
- **Log Center**: cross-pod aggregated queries
- **Notification channels**: change-plan lifecycle events, cluster alerts, and Warning events all push out
- **GPU and accelerators**: card-level ownership with an explicit exact/inferred split, NVSentinel conditions surfaced as-is, and queue attribution; upstream has no such module, and the community proposal was closed with "build it as a plugin"

## AI

The two implementations are **separate and incompatible**:

- Kite uses `pkg/ai/mcp_server.go` with API key auth
- KubeOsprey uses its own `pkg/mcpserver` with the signed-in user's context, so tool calls run through permission checks
- KubeOsprey routes AI mutations through **change-plan approval** by default — the model cannot touch production directly
- Pending-action sessions persist for 24 hours

## Performance

- The informer cache strips CRD `openAPIV3Schema` and Secret payloads; detail pages read the full object straight from the API server
- Common resources are pre-warmed so the first screen does not fire a burst of LISTs
- QPS/Burst and cache sync timeout are tunable per cluster

## Security hardening

Shipped in several rounds:

| Area | Approach |
| --- | --- |
| SSRF in image tag lookup | Private registry allowlist; anything else is rejected |
| WebSocket hijacking | Same-origin validation with a loopback exception |
| Proxy response injection | Strip origin-wide headers and sandbox responses |
| Impersonation | Strip caller-supplied `Impersonate-*` headers before forwarding, preventing privilege escalation |
| Startup secrets | Refuse to start on the default key or anything under 32 characters |
| API key comparison | Constant-time compare, closing the timing side channel |
| Login errors | No longer echo provider internals back to the client |
| Audit queries | Page size capped at 100 |

## Upstream is still absorbed

The fork is not a one-way cut. Upstream security fixes and features land here in batches — TLS support, SSRF protection, WebSocket same-origin checks, CRD cache stripping, and the expanded monitoring charts are all merged.

The rule: **security and correctness first; UI and AI work is either ported or rewritten depending on how far the structures diverged**.

## Known leftovers

Node pool labels still use the upstream `kite.io/node-pool` key. Renaming it would invalidate labels on existing nodes, so it stays.

## Which one to use

- Want a lightweight console that tracks upstream closely: use Kite
- Need approval flows, fine-grained permissions, audit, private-cluster onboarding, offline licensing: use KubeOsprey
- Already on Kite and migrating: rename the env vars, re-import kubeconfigs; the data model is otherwise close