# Letting Claude Code / Cursor operate production K8s safely: a read-only MCP sandbox + ChangePlan approval and blast-radius analysis in practice

The biggest risk of connecting coding agents like Claude Code or Cursor to a production Kubernetes cluster is never "what it can do" but "what it can do in a single sentence". The KubeOsprey Agentic Ops gateway answers this with three security gates: **identity gate (RBAC) → read-only sandbox (the MCP tool surface) → approval gate (the ChangePlan state machine)**. This article dissects each layer against the real implementation — [`pkg/mcpserver/tools.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/mcpserver/tools.go), [`pkg/ai/tool_authorization.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/ai/tool_authorization.go), [`pkg/changeplan/service.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/changeplan/service.go) and [`pkg/changeplan/blast_radius.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/changeplan/blast_radius.go).

## How you plug in

The MCP endpoint is the Streamable HTTP endpoint `/api/v1/mcp` exposed by `pkg/mcpserver/server.go`; configure Claude Code / Cursor as described in [MCP Server](./mcp-server). The essentials:

- **Identity reuses the existing login** (session or API key); the shared auth middleware resolves it into a `model.User` before the handler runs — the agent gets no separate super-identity.
- **Toggle and rate limit are runtime settings**: `MCPEnabled` is DB-driven (bootstrap default off), and each user gets a per-minute tool-call budget, default 60 (the sliding-window `rateLimiter` in `auth.go`, adjustable in settings); calls above the budget are rejected outright.

## Gate 1: the tool surface is itself a read-only sandbox

`pkg/mcpserver/tools.go` registers six tool groups: core resources (`list_clusters`/`list_namespaces`/`list_resources`/`get_resource`), workloads (`list_workloads`/`get_workload`/`get_workload_history`), pods (`get_pod`/`get_pod_logs`, log tails hard-capped at 1000 lines), access (`list_events`/`list_endpoints`/`check_permission`), metrics (`get_node_metrics`/`get_pod_metrics`/`prometheus_query`/`prometheus_query_range`) and GPU (`get_gpu_overview`/`list_gpu_nodes`/`get_gpu_queue`/`get_gpu_diagnosis`/`get_gpu_finops`).

Two structural guarantees:

1. **There is no direct write tool on the MCP surface.** `dangerLevelReadOnly = "LOW"`; writes have exactly one path — the ChangePlan below. Every tool carries the `ReadOnlyHint` MCP annotation and returns its payload wrapped in a `{dangerLevel, data}` envelope, so clients can grade their UI accordingly.
2. **Every call passes RBAC first.** `dispatchTool` runs in order: resolve the user → resolve the target cluster → `permissions()` declares the required permissions → `authorizeToolCall` checks each with `rbac.CanAccess` (the first unmet one aborts) → execute → `recordAudit` writes an `MCPAuditLog` (user, tool, cluster, args summary truncated to 512 chars, duration, success and error). Failures are audited too.

Permission declarations are derived per tool and per argument. For example `get_pod_logs` requires the `pods/log` verb in that namespace (`requiredToolPermissions` in `pkg/ai/tool_authorization.go`); `query_prometheus` requires pods read across all namespaces; the five GPU tools gate on cluster access only (`ClusterOnly`), but the diagnosis report internally re-checks `pods/log` **per namespace inside `pkg/gpu`** — logs of pods without permission are never fetched at all (see the [causal-diagnosis deep dive](./causal-diagnosis-eval)).

The linchpin is `RunTool` in `pkg/ai/tool_authorization.go`: the single execution entry for MCP tools, it first consults the `readOnlyTools` whitelist (11 read-only tools); anything outside it simply **does not exist** on this surface — `"tool %q is not available on this surface"`. The same `AuthorizeToolForUser` also serves the chat assistant, so both entrances share one permission semantics; there is no "chat blocks it, MCP leaks it" fork.

## Gate 2: writes may only exist as ChangePlans

`planMutationTools` defines the six approvable write tools: `create_resource`, `apply_resource`, `update_resource`, `patch_resource`, `delete_resource` and `helm_upgrade_release`. They cannot execute directly on the MCP surface — only as steps of a change plan. Chat behaves the same way: when `ExecuteTool` sees a write tool with plan mode enabled, it reroutes through `SubmitMutation` (`pkg/changeplan/chat_router.go`) to produce a pending plan instead of executing.

The plan tool family on the MCP surface (`pkg/mcpserver/plan_tools.go`): `create_change_plan` → `append_change_plan_step` → `finalize_change_plan` → `get_change_plan_status` → `apply_change_plan`. The agent orchestrates and observes; humans approve.

## Gate 3: the ChangePlan state machine and the one-time token

The state machine implemented in `pkg/changeplan/service.go`:

```
CREATED → PENDING → APPROVED → APPLYING → APPLIED / FAILED
                ↘ REJECTED            ↘ (token consumed; replays fail)
        (TTL expiry → EXPIRED)
```

Each security property maps to the implementation:

- **The creator cannot approve their own plan**: `ApprovePlan`/`RejectPlan` reject when `plan.UserID == approver.ID`.
- **One-time approval token**: `CreatePlan` generates a 32-byte crypto/random hex token, stores it encrypted as a `SecretString` and **returns it exactly once** in the creation response. `ApplyPlan` compares with `subtle.ConstantTimeCompare` and completes the `APPROVED → APPLYING` CAS together with clearing the token in one UPDATE — replays and concurrent double-applies both fail on `RowsAffected == 0`.
- **Server-side dry-run**: `AppendStep` runs `ai.DryRunMutation` for each step and stores before/after object snapshots on the step (`BeforeJSON`/`AfterJSON`), so approvers see real diffs, not prose.
- **Double RBAC check**: the creator is authorized once at append time; `ApplyPlan` re-authorizes through `ai.ExecuteMutation` at apply time — a plan whose permissions were revoked during approval cannot execute.
- **Sequential execution, stop at first failure**: after a failed step the rest are marked `skipped after earlier failure`; the plan lands in `FAILED` and notifies.
- **TTL expiry**: `expireStalePlans` flips overdue PENDING plans to `EXPIRED` before every query and operation.
- **Notifications and audit throughout**: PENDING / APPLIED / FAILED events go out via `pkg/notify` to configured channels (DingTalk/Feishu/Slack/webhook); state transitions hit klog and the audit trail.

## Blast-radius analysis: approvers see the explosion radius first

`pkg/changeplan/blast_radius.go` computes a per-step `StepImpact` and aggregates the plan-level `BlastRadius` **on every** `AppendStep`:

- Target extraction: the affected object is parsed from tool args (kind/name/namespace/nodeName/yaml, with Helm releases recognized separately).
- Read-only probes (5-second timeout, best-effort, never blocking plan creation): the workload's replica count, the **live pod count** its selector matches and their GPU requests (`nvidia.com/gpu`/`amd.com/gpu`); node operations count every live pod on the node.
- Risk grading via `stepRisk`: node-level operations and deletion of cluster-critical resources (Namespace/Node/PV/CRD/webhook configs, the `coreKinds`) = **critical**; deleting a workload or modifying a critical resource = high; a Helm upgrade touching GPUs = high; `create_resource` = low.
- Aggregation: the plan takes the maximum step risk; **a destructive step spanning ≥2 namespaces bumps the risk one more level** with an explicit reason; the plan's `DangerLevel` only ever rises.

The approval center therefore shows a quantified impact like "this change touches 3 workloads across 2 namespaces, involves 8 GPUs and contains a deletion", not a one-line description.

## End-to-end sequence

Take "restart a wedged training rank":

1. The agent (Claude Code) calls `get_gpu_diagnosis` (read-only, RBAC-checked, audited) and receives the `nccl_collective_stall` finding plus its `SuggestedPlan`;
2. `create_change_plan` opens the plan and yields the one-time token; `append_change_plan_step` submits the `delete_resource` step — the server-side dry-run and blast-radius computation happen right there;
3. `finalize_change_plan` moves it to PENDING and the notification channels receive the summary; a human approves in the UI (the creator themselves is refused);
4. The agent polls `get_change_plan_status`, sees APPROVED, then calls `apply_change_plan(plan_id, token)`: constant-time token compare + CAS consumption → step-by-step execution (RBAC re-checked) → APPLIED;
5. Any replay (the same token again) and any second apply fail; the whole flow is covered by MCP audit logs plus the plan's traceable status history.

## Summary

The trade-off of this design is explicit: give up the thrill of "agent mutates the cluster directly" in exchange for **auditable, refuseable and traceable** production-grade agent operations. The read-only sandbox lets the agent's everyday value (reading state, tailing logs, running diagnoses) land at zero risk; the entire energy of writes is funneled into an approval pipeline with dry-runs, blast radius and one-time tokens. For the integrating side, all it takes is an MCP client configuration and an existing set of RBAC roles.

Further reading: [MCP Server](./mcp-server), [Change Plans](./change-plans), and the [GPU FinOps deep dive](./gpu-finops-case).
