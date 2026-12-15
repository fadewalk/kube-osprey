# GPU and Accelerators

The GPU page answers exactly three questions:

1. **Which physical card is a pod holding right now** — per card and per container, not just "this node has eight cards".
2. **Why is this node unusable** — the conclusions NVIDIA NVSentinel and node-problem-detector already publish as Node Conditions, shown as-is. We do not invent a second health model.
3. **Where is queued GPU work stuck** — the scheduler's own reason, grouped into four conclusions you can act on.

It is a **read-only observation surface**: it does not allocate, partition, evict or reset anything. Those jobs already have dedicated components, and a re-implementation would only do them worse.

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

Three cluster-scoped endpoints, with the same auth as the rest of the cluster API (session plus the `X-Cluster-Name` header).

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

## Installing it as a plugin

The same page also ships as a **plugin package** under `plugins/gpu/`, for clusters that would rather not upgrade the host:

```bash
cd plugins/gpu
pnpm install
pnpm run build   # type-check and build
pnpm run pack    # produces kube-osprey-gpu-<version>.tar.gz
```

Upload the archive through **Plugins → Install from file**; once enabled, "GPU & Accelerators" appears under the Application group. The plugin is frontend-only and still calls the three `/api/v1/gpu/*` endpoints above, so the backend must be this repository's build — if the host lacks those endpoints the page reports the error instead of inventing data.

With the plugin installed, both the built-in Accelerators entry and the plugin entry appear in the sidebar and show identical data. Hide either one in the sidebar settings if you only want a single entry.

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


## Differences from upstream Kite

- Upstream Kite has no GPU code and no corresponding page; a community PR for a card-level view was closed with the suggestion to build it as a plugin and never merged.
- KubeOsprey ships it as a **built-in module** rather than an installable plugin, for a concrete reason: card-level ownership needs a backend that aggregates Nodes, Pods, Conditions and Taints, while Kite's plugin mechanism allows frontend code only and cannot register backend APIs.
- The differentiating capabilities are: **card-level ownership with an explicit exact/inferred split**, **NVSentinel conditions surfaced directly**, **queue attribution**, and **the same semantics across clusters**.

## What this page does not do

Stated plainly so expectations stay aligned:

- No historical GPU utilization curves (Prometheus/DCGM and the monitoring page own that).
- No MIG partitioning or vGPU slicing (GPU Operator and HAMi own that).
- No eviction, cordon or GPU reset (NVSentinel owns that).
- No mutation of cluster state: the only button on this page is Refresh.