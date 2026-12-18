# Why AI teams don't need another heavyweight K8s PaaS: single-binary GPU waste hunting and FinOps cost governance

The GPU predicament of a small or mid-sized AI team always looks the same: a few dozen cards, a few namespaces, a mix of training and serving workloads — and one day somebody asks "where did our cards go, and how many are spinning idle?". Deploying a multi-cluster management platform, a fleet of agents and a dedicated metrics pipeline to answer that question usually costs more than the problem itself.

KubeOsprey's answer is: **one binary, zero intrusion, read-only observation + approval-gated remediation**. This article dissects, at the source level, how the GPU FinOps capability is implemented in [`pkg/gpu/finops.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/finops.go) and [`pkg/prometheus/gpu_metrics.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/prometheus/gpu_metrics.go), and why this design needs no heavyweight PaaS by construction.

## One report, two questions

`GET /gpu/finops` (`GetFinOps` in `pkg/gpu/finops.go` → `BuildFinOps` in `pkg/gpu/service.go`) returns a `FinOpsReport` that answers exactly two things:

1. **Where the GPU budget went** — the static allocation section: how many cards each namespace requests, on which nodes and card models, and what share of the cluster's allocatable cards that represents (`buildFinOpsStatic`).
2. **How much of it is wasted** — the dynamic section: Prometheus/DCGM window-averaged idle cards, zombie allocations (`zombie_alloc`), multi-GPU skew and vLLM/SGLang inference service metrics.

The static section depends on the Kubernetes API alone: node allocatable, container-level accelerator limits of pods, node placement and card-model labels. It is **always populated** — which is the foundation of the graceful degradation below.

## Three shapes of waste and their thresholds

`GetIdleGPUCandidates` in `pkg/prometheus/gpu_metrics.go` turns "waste" into two decidable signals:

| Shape | Rule | Suggested action |
| --- | --- | --- |
| **Fully idle** `fully_idle` | window-average SM utilization ≤ threshold (default 15%) **and** framebuffer usage ≤ 256 MiB (`gpuFullyIdleMemLimitMiB`) — a real CUDA context allocates far more, so below this nothing landed on the card | Remove it from the pool, descale the node, or schedule pending GPU jobs on it |
| **Zombie allocation** `zombie_alloc` | utilization ≤ threshold but framebuffer is held — a workload owns the card without computing | Restart or scale down the workload; investigate the stalled process |
| **Multi-GPU skew** | a pod requested ≥2 cards and, over the window, at least one card averages >50% while at least one sits ≤10% (`skewBusyUtilPct`/`skewIdleUtilPct` in `pkg/gpu/finops.go`) | Usually a data pipeline or parallelism config that cannot feed all cards — reduce the card count or fix the code |

DCGM series are merged per physical card (`gpuCardKey`: by UUID when present, otherwise node + gpu index) and tolerate label drift across dcgm-exporter versions — the node label tries `node`/`hostname`/`Hostname`/`kubernetes_node`/`instance`, the pod label `pod`/`exported_pod`/`podname` (the `firstLabel` family). Merging stays correct even when exporter setups disagree between clusters.

## MIG and shared cards: nobody loses attribution

Card-level attribution lives in `pkg/gpu/handler.go`:

- `acceleratorLimit` sums **every** accelerator resource name in a container's limits: the whole-GPU keys (`nvidia.com/gpu`, `amd.com/gpu`, …) plus all `nvidia.com/mig-*` slices, so MIG clusters never undercount requests.
- `buildNodeGPU` aggregates per-profile slices into capacity/allocatable on MIG-only nodes (`mig.strategy=single`); mixed-strategy nodes count whole cards and slices as distinct pools.
- Time-sliced/vGPU setups (HAMi included): every occupant of a shared card is kept in the `Owners` list and flagged `VGPU`; the first occupant remains only as a backward-compatible primary. "Allocated > physical cards" is therefore presented honestly as the normal result of virtualization, not a counting bug.

## Graceful degradation without Prometheus

This is where the "lightweight" philosophy shows. `BuildFinOps` behaves as follows:

- Cluster has no Prometheus configured: the report is marked `dcgmAvailable=false` with a `degradedReason` ("prometheus is not configured for this cluster; showing static allocation only") while the static allocation table returns normally.
- Prometheus reachable but no DCGM series: the same degradation, with the reason taken from the query warnings.
- A single query fails: it only lands in `notes` and never fails the whole report (`mergeProm` folds each error into one note).
- While degraded, every collection field serializes as `[]`, not `null` — the frontend needs no null branch.

Likewise, the window parameter goes through a whitelist (10 values from `5m` to `7d`, `resolveGPUWindow`); anything else is rejected **before** it can be interpolated into PromQL, eliminating the injection surface of pasting untrusted input into a query expression. The node filter additionally passes a strict Kubernetes node-name pattern (`gpuNodeNamePattern`).

## From "spotting waste" to "reclaiming waste"

Every finding on the diagnosis side (see the [causal-diagnosis deep dive](./causal-diagnosis-eval)) can carry a `SuggestedChangePlan` — a pre-filled remediation whose tool name and args match the `pkg/ai` plan-mutation tool schema verbatim, so the frontend can `POST /api/v1/change-plans` unchanged:

- hardware fault (e.g. Xid 79) → `patch_resource` sets `spec.unschedulable=true` on the node (the `kubectl cordon` equivalent);
- wedged rank / CUDA OOM → `delete_resource` removes the pod so its controller recreates it.

In other words, "release this wasted card" is always a **change that passes the approval state machine** (see the [MCP safety gateway deep dive](./mcp-changeplan-safety)), never a button that executes directly on the diagnosis page. That is the safe cost-governance loop in a single-binary form factor.

## Cost comparison with a heavyweight PaaS

| Dimension | Heavyweight GPU PaaS | KubeOsprey |
| --- | --- | --- |
| Deployment surface | control plane + per-node agents + metrics pipeline (often scheduler changes) | one binary; optional cluster-agent reverse tunnel; Prometheus/DCGM optional |
| Intrusiveness | device-plugin replacement, kernel tuning, scheduler extensions | zero intrusion: read-only Discovery/Dynamic Client + existing exporter series |
| Behavior on missing data | pages error out until every component is present | static allocation always works; dynamic sections state their degradation reason |
| Change safety | tied to the platform's own permission model | every remediation goes through ChangePlan approval + blast-radius analysis + audit |

## Getting started

1. Wire Prometheus to the cluster per [Prometheus Setup](../config/prometheus-setup) (clusters already running dcgm-exporter work out of the box); static allocation works without it.
2. Open the FinOps view on the GPU page (see [GPU & Accelerators](./gpu)) and pick a window and utilization threshold.
3. Remediate waste candidates through change plans: [Change Plans](./change-plans).
4. The AI assistant / MCP clients can fetch the same report via the read-only `get_gpu_finops` tool (see [MCP Server](./mcp-server)).
