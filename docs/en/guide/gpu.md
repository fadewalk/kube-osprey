# GPU and Accelerators

The GPU page answers exactly five questions:

1. **Which physical card is a pod holding right now** — per card and per container, not just "this node has eight cards".
2. **Why is this node unusable** — the conclusions NVIDIA NVSentinel and node-problem-detector already publish as Node Conditions, shown as-is. We do not invent a second health model.
3. **Where is queued GPU work stuck** — the scheduler's own reason, grouped into four conclusions you can act on.
4. **Where did the GPU budget go, and how much of it is wasted** — namespace-level static allocation, plus Prometheus/DCGM-backed zombie-card and multi-card-single-use detection.
5. **What broke in training or inference, and how to fix it** — cross-layer causal diagnosis chains Xid codes, log fingerprints, NCCL and startup timing into one evidence trail, and can generate a remediation change plan in one click.

It is a **read-only observation surface**: it does not allocate, partition, evict or reset anything. Those jobs already have dedicated components, and a re-implementation would only do them worse. Remediation goes through the human approval of [Change Plans](./change-plans), never through the diagnosis page directly.

## Getting started

Nothing to install. A node appears here as soon as it advertises the extended resource:

- NVIDIA: `nvidia.com/gpu` (from nvidia-device-plugin or GPU Operator)
- AMD: `amd.com/gpu` (from amd-device-plugin)

Open **Accelerators** in the sidebar. If your sidebar configuration predates this module, the sidebar shows an update hint — apply it, or navigate to `/gpu` directly.

::: tip Running alongside HAMi
With HAMi installed, the resource name is still `nvidia.com/gpu`, and this page keeps working. When HAMi slices one card across several pods, multiple pods point at the same card and "allocated" can exceed the physical count. That is virtualization working, not a counting bug.
:::

## Reading the page

![GPU and accelerators](/screenshots/gpu.png)

### The four numbers

| Metric | Meaning | When to watch it |
| --- | --- | --- |
| Total cards | Sum of `nvidia.com/gpu` capacity over GPU nodes | Reconcile against procurement or quota |
| Allocated | Cards claimed by pods, slices included | Sustained low usage means idle spend |
| Free cards | Capacity minus allocated | Plenty free but pods still queued? Read the attribution below |
| Queued GPU pods | Pods requesting a GPU that are not scheduled | Anything above zero needs a reason |

### Node cards

One card per GPU node:

- **Card tiles**: one tile per card. Solid = claimed, dashed = idle.
  - Deep solid: ownership came from the GPU UUID the device plugin wrote into the container, **exact**.
  - Light solid: the pod only declared a count (e.g. `nvidia.com/gpu: 2`), **inferred**.
- **Owner list**: `#index namespace/pod`, tagged `Exact` or `Inferred`.
- **Health conditions**: non-standard Node Conditions only (`Ready`, `MemoryPressure` and friends are omitted). Red means the condition currently reports a fault; grey means it currently reports normal.
- **Taints**: `NoSchedule` / `NoExecute` only, because only those actually keep pods off a node.
- **Driver / CUDA**: from node labels, useful for image compatibility.

The `Quarantined` marker means the node is cordoned or carries a `NoSchedule` taint — exactly how NVSentinel removes a faulty card from rotation, so this marker usually means an upstream component already acted.

### Queue attribution

| Reason | Scheduler wording | What to do |
| --- | --- | --- |
| Not enough cards | `Insufficient nvidia.com/gpu` | Add capacity, wait, or request a smaller slice |
| Taint mismatch | `untolerated taint` | Node is quarantined or reserved; check whether a toleration is appropriate |
| Selector mismatch | `didn't match Pod's node affinity/selector` | Wrong label, or the target pool has no cards |
| Nodes unschedulable | `node(s) were unschedulable` | Node is cordoned or all are NotReady |
| Other | none of the above | The raw scheduler message is kept in the table — read it |

**The message column is never paraphrased.** Any grouping simplifies something, so the original stays visible.

## How ownership is resolved

Kubernetes treats accelerators as a **counted extended resource**: the node says "I have eight", the pod says "I want two", and no card index changes hands. Card-level ownership has to be reconstructed, via two paths:

1. **Exact UUID binding** (preferred). After allocating, nvidia-device-plugin writes the concrete UUIDs into the container environment as `NVIDIA_VISIBLE_DEVICES` (AMD: `AMD_VISIBLE_DEVICES`). With a UUID we can pin a pod to a specific card.
2. **Count-based inference** (fallback). When the pod has no UUIDs (`all`, an old device plugin, or HAMi taking over), cards are filled in order after the already-claimed slots.

::: warning Limits of inference
An inferred index is a **display slot**, not a physical ordering. The Kubernetes API does not expose intra-node card ordering, and this page does not pretend to know it. Inferred rows are always labelled `Inferred`; read them as "one of these cards belongs to the pod", not "card 0 exactly".

The same applies to UUID-to-slot mapping: UUIDs are mapped onto slots `0..N-1` with a stable hash so the same UUID lands in the same tile across refreshes, but the slot number itself carries no physical meaning.
:::

## Division of labour

| Component | Responsible for | Relation to this page |
| --- | --- | --- |
| NVIDIA device plugin / GPU Operator | Letting pods claim cards | Supplies `nvidia.com/gpu` and UUID env vars — the data source for ownership |
| HAMi | Sharing one card between pods | Compatible; sliced cards show up as multiple pods per card |
| NVIDIA NVSentinel | Fault detection, quarantine, reset | This page reads its Conditions and Taints; **no duplicate detection** |
| DCGM Exporter + Prometheus | Temperature, power, utilization, memory over time | No charts here; go to the monitoring page for trends |
| Scheduler (default or Volcano) | Deciding placement | This page reads its failure reasons; **no interference** |

In one line: **allocation belongs to device plugin and HAMi, healing to NVSentinel, time series to DCGM — this page explains all three.**

## HTTP API

The three base endpoints are below; `/gpu/scheduling`, `/gpu/diagnosis` and `/gpu/finops` are documented in their own sections. All are cluster-scoped, with the same auth as the rest of the cluster API (session plus the `X-Cluster-Name` header).

```bash
# Roll-up
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/overview

# Nodes and card-level view
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/nodes

# Queue attribution
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/queue
```

Excerpt of `/gpu/nodes`:

```json
{
  "nodes": [
    {
      "name": "gpu-a100-01",
      "ready": true,
      "schedulable": true,
      "vendor": "nvidia",
      "model": "NVIDIA-A100-SXM4-80GB",
      "capacity": 4,
      "allocated": 3,
      "free": 1,
      "quarantined": false,
      "cards": [
        { "index": 0, "owner": { "namespace": "ml", "pod": "inference-api" }, "attribution": "inferred" },
        { "index": 1, "owner": { "namespace": "ml", "pod": "train-resnet" }, "attribution": "uuid" }
      ],
      "health": [
        { "type": "GpuXidError", "status": "True", "reason": "Xid79", "message": "GPU has fallen off the bus", "problem": true }
      ],
      "taints": [{ "key": "nvidia.com/gpu", "value": "unhealthy", "effect": "NoSchedule" }]
    }
  ]
}
```

Field semantics:

- `problem` is derived from the condition name: names containing `Ready`, `Healthy`, `Loaded`, `Available` or `OK` mean `True` is good news; everything else (`XidError`, `ThermalWarning`, …) means `True` is a fault. The heuristic lives in `conditionIsProblem` in `pkg/gpu/handler.go`.
- `quarantined` means the node is cordoned or carries a `NoSchedule`/`NoExecute` taint.
- `allocated` sums pod-side GPU requests and may exceed `capacity` under HAMi slicing.

## Behaviour on large clusters

On a 1000-node cluster with tens of thousands of pods, this page deliberately does three things:

1. **No extra API server traffic.** The project runs controller-runtime informer caches; the GPU module reads the cache and issues no list/watch of its own.
2. **Pods are bucketed by node once.** Attribution only scans pods on the same node as the accelerator, turning O(nodes × pods) into O(pods).
3. **The page polls every 30 seconds instead of pushing.** GPU occupancy does not need second-level freshness, and polling survives gateways better than long-lived connections.

When no node advertises accelerators, the module returns an empty list and never walks pods.

## Three common situations

**A training job keeps dying and you suspect one card**

The node card shows a red `Xid79`, the node carries `nvidia.com/gpu=unhealthy:NoSchedule`, and it is marked `Quarantined` — NVSentinel already found the fault and pulled the machine out. What remains is confirming the affected pods rescheduled.

**Cards look free but a job stays Pending**

Read the queue attribution. `Taint mismatch` means the target node is quarantined or reserved; `Not enough cards` often means fragmentation — four cards total, two held by single-card jobs, so a four-card request cannot fit.

**Two pods show the same card**

Usually HAMi slicing or memory sharing, which is expected. If neither is installed, check whether something sets `NVIDIA_VISIBLE_DEVICES=all` and bypasses the device plugin; that usage is outside scheduler accounting, and this page can only report the conflict honestly.

## Which training run a card belongs to

Stopping at the pod name is useless in a real cluster: `train-resnet-worker-0` is one of forty replicas, while the name on the call is `PyTorchJob/train-resnet`.

The page walks ownerReferences upward, at most four hops:

- Pod -> ReplicaSet -> Deployment
- Pod -> Job -> CronJob
- Pod -> Job -> JobSet
- Pod -> PyTorchJob / TFJob / RayCluster / RayJob / InferenceService

The walk uses the **dynamic client**, so any CRD the cluster has installed is readable without linking that operator's Go types. Kubeflow, KubeRay, JobSet and KServe are all the same code path.

Cost is one list per kind per namespace per layer, not one get per pod: a hundred pods sharing three Jobs cost one request.

When a hop cannot be read — CRD removed, RBAC too narrow, object already collected — it degrades to the closest parent it could prove instead of failing, and a bare pod shows as `Pod/xxx`.

<figure>
  <img src="/screenshots/gpu-workload.png" alt="Card attributed to a TrainingRun" />
</figure>

## Queues and gang scheduling

A pending pod has three different causes and a pod list shows none of them:

1. No free cards (the scheduler says insufficient)
2. Quota not granted (Kueue never reserved it)
3. Gang not filled (Volcano is one member short)

`GET /api/v1/gpu/scheduling` reads both systems:

- **Kueue**: each ClusterQueue's flavorsUsage (used and borrowed), pendingWorkloads, admittingWorkloads, plus unadmitted Workloads with their reason, and LocalQueue holdings
- **Volcano**: each PodGroup's `status.running` against `spec.minMember`; `running < minMember` is a gang that will never start on its own

Versions are not hard-coded: discovery is asked for the group's preferred version first. Kueue `v1beta2` renamed `flavorsUsage` to `flavorsReservation`, so both keys are tried and an upgrade never blanks the page.

A cluster running neither component is the common case: the response is empty with a note, never a 500.

## GPU FinOps and waste insights

![GPU FinOps and waste insights](/screenshots/gpu-finops.png)

`GET /api/v1/gpu/finops` answers "where did the GPU budget go, and how many cards are being wasted". The report has two layers:

**Layer one: namespace static allocation (always present).** Derived from Kubernetes state alone: how many cards each namespace's pods request, on which nodes and card models, and what share of the cluster's allocatable cards that is. The summary gives cluster-wide capacity, requested count and request ratio. This layer needs no monitoring stack — it is the baseline table for reconciling with tenants and teams the moment KubeOsprey is installed.

**Layer two: waste detection (needs Prometheus + DCGM, best effort).** Once Prometheus is configured, window averages flag three kinds of waste:

| Kind | Rule | Meaning |
| --- | --- | --- |
| `fully_idle` | SM utilization at or below the threshold for the whole window, framebuffer barely used | The card is idle: schedule queued jobs onto it, or scale the node down |
| `zombie_alloc` | SM utilization at or below the threshold, but a workload holds the framebuffer | A zombie holds the card: a process keeps memory without computing — restart or scale it down |
| Multi-card skew | A pod requests several cards; over the window some stay busy (≥50%) while others idle (≤10%) | Asked for 8 cards, drives 2: shrink the request and give the rest back to the pool |

Parameters: `?window=` accepts the whitelist `5m/15m/30m/1h/3h/6h/12h/24h/2d/7d` (default `1h`); `?utilThreshold=` is clamped to 0–100 (default 15). A window outside the whitelist is rejected with a 400 rather than interpolated into PromQL.

::: tip Graceful degradation without DCGM
With Prometheus unconfigured, DCGM series missing, or the query failing, the report never errors: `dcgmAvailable=false` plus a `degradedReason`, waste counters zeroed, and the static allocation returned as usual. A cluster without monitoring sees "the baseline table first, the waste list once monitoring is wired up", not an empty page.
:::

::: tip Turning the cost estimates off
Teams running a self-built datacenter that does not bill against cloud vendor rates can turn GPU cost estimates off in "Settings → General": the FinOps panel and the AI Ops overview hide hourly/monthly estimated costs, the currency switch and the per-card rate, and the CSV/JSON exports drop the money fields too — card counts and compute efficiency stay visible.
:::

## Cross-layer causal diagnosis for training and inference

![Cross-layer causal diagnosis](/screenshots/gpu-diagnosis.png)

`GET /api/v1/gpu/diagnosis` folds node Conditions, pod status, events, queue and scheduling state, pod logs, and DCGM metrics into one report: a list of **findings**, each with a severity (critical/warning/info), a stable `code`, the subject (node/pod/top-level workload), and **evidence kept verbatim** — like queue attribution, evidence is never paraphrased.

On top of the evidence, the causal engine does four things:

1. **NVIDIA Xid hardware/software grading.** Xid codes are extracted from five places: Node Conditions, events, container termination states, pod logs, and DCGM. Known codes are graded against a dictionary — hardware entries (48/63/64/74/79/95, e.g. double-bit ECC, fallen-off-the-bus, NVLink failure) conclude "isolate the node and open a hardware ticket"; software entries (13/31/43/45, e.g. out-of-bounds access, kernel hung and preempted) conclude "fix the workload, the hardware is fine". Codes outside the dictionary are not guessed: they are labelled as unknown Xid with a pointer to the NVIDIA reference.
2. **RBAC-gated read-only log fingerprints.** The diagnosis pulls log tails from sampled GPU pods and matches fingerprints (NCCL keywords, Xid, OOM, …), checking the current user's `pods/log` permission per namespace before each pull; skips are counted and noted in the report. Fingerprints are read-only matches, and per-user enrichment is never written back to the shared cache — one user's log visibility never leaks into another user's report.
3. **NCCL slow-node correlation.** Per-rank signals are grouped by top-level workload: several ranks with strong NCCL fingerprints, restart counts diverging across ranks, or NCCL errors while every card sits below 5% utilization all resolve to "collective stalled", naming the suspected ringleader (most restarts, tie-broken by lowest utilization) — a slow node or bad rank keeps every healthy rank waiting.
4. **Inference recognition and startup breakdown.** vLLM, SGLang, TGI and Ollama engines are recognized with their model names; slow-starting GPU pods get their startup split into stages: `scheduling_wait → image_pull → init_container → model_load → container_start` (container-start-to-Ready is labelled model loading for inference pods). Past 3 minutes the finding is info, past 5 minutes warning — see whether the image pull or the weight load is the bottleneck before optimizing anything.

Each finding also carries a `rootCauseCategory` (`hardware_fault`, `software_cuda_error`, `memory_exhaustion`, `collective_timeout`, …), separating "what broke" from "how to fix it".

## From diagnosis to remediation: one-click change plans

Findings with a remediation attach a pre-filled `suggestedPlan`, currently two kinds:

- **Quarantine a faulty node**: `patch_resource` sets the Node's `spec.unschedulable` to true (the equivalent of `kubectl cordon`); draining and the hardware ticket stay human decisions.
- **Restart a wedged pod**: `delete_resource` deletes the pod and lets its controller recreate it with a fresh GPU context.

The step `toolName`/`args` match the validation rules of `POST /api/v1/change-plans` verbatim and can be submitted as-is (at most 20 steps per plan). Submitting jumps to the [Change Plans](./change-plans) page, with `?planId=` opening the approval detail directly.

::: warning The zero-intrusion principle is unchanged
The diagnosis page itself still mutates nothing. The "one click" produces a **pending change plan**: the plan's creator cannot approve it themselves, nothing happens before a human approves, and an applied plan can still be rolled back. KubeOsprey only diagnoses and keeps the books in this loop — the authority to act stays with people.
:::


## Differences from upstream Kite

- Upstream Kite has no GPU code and no corresponding page; a community PR for a card-level view was closed with the suggestion to build it as a plugin and never merged.
- KubeOsprey ships it as a **built-in module** rather than an installable plugin, for a concrete reason: card-level ownership needs a backend that aggregates Nodes, Pods, Conditions and Taints, while Kite's plugin mechanism allows frontend code only and cannot register backend APIs.
- The differentiating capabilities are: **card-level ownership with an explicit exact/inferred split**, **NVSentinel conditions surfaced directly**, **queue attribution**, **the same semantics across clusters**, **FinOps waste insights (zombie cards and multi-card skew)**, and **cross-layer causal diagnosis with a remediation-plan loop**.

## What this page does not do

Stated plainly so expectations stay aligned:

- No historical GPU utilization curves (Prometheus/DCGM and the monitoring page own that; FinOps gives window conclusions, not curves).
- No MIG partitioning or vGPU slicing (GPU Operator and HAMi own that).
- No eviction, cordon or GPU reset (NVSentinel owns that; a diagnosis-suggested cordon is also just a pending change plan).
- No direct mutation of cluster state: the only write path this page can trigger is "generate a remediation plan", and execution always happens after a [Change Plan](./change-plans) is approved.