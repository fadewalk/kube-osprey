# AI Infra Landing Map

KubeOsprey is a **lightweight, cloud-native, AI-native** Kubernetes workspace. The AI Infra Landing Map aligns the 7 layers and 69 components of [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) with what is actually installed in the current cluster:

- **What you have**: runtime evidence from CRDs, workloads, node resources and the Prometheus integration;
- **What is missing**: a review list based on Atlas must-know components and layers;
- **Why it matters**: each component carries its Atlas description plus topic, course and handbook links.

It is a **read-only landing map** — not an installer, scheduler or another control plane. KubeOsprey does not install GPU Operator, Kueue, vLLM or Argo CD for you; it aligns the map with the field.

![AI Infra Landing Map](/screenshots/ai-infra-en.png)

## Getting started

Open **AI Infra Map** in the sidebar (path `/ai-infra`). Nothing extra needs to be installed; anyone with access to the current cluster sees:

- detected components and evidence (for example `Deployment gpu-operator/gpu-operator · 1/1 ready`);
- components not detected, with manual verification hints;
- links from each component to its Atlas topic, interactive course and AI-Fundamentals handbook.

If your sidebar configuration predates this page, apply the update hint or navigate directly to `/ai-infra`.

::: tip Plugin edition
If you do not want to upgrade the main binary, install the `plugins/ai-infra-atlas` plugin (`AI Infra Map`). It reuses the same backend API with identical detection semantics; download `kube-osprey-ai-infra-atlas-0.1.0.tar.gz` from the GitHub Release assets.
:::

## Reading the page

### Four top-level numbers

| Metric | Meaning |
| --- | --- |
| Components detected | Components with runtime evidence / total Atlas components (69) |
| Must-know coverage | How many of Atlas's 39 "must-know" components were detected |
| Layers covered | Layers with at least one detected component, out of 7 |
| GPU resources | Advertised GPU resources and GPU node count |

### Layers and filters

The page follows Atlas's seven layers:

1. **L1 Compute & devices** — how GPUs are discovered, partitioned and allocated;
2. **L2 Queue & scheduling** — Kueue, Volcano, KAI, Koordinator and peers;
3. **L3 Training orchestration** — Kubeflow Trainer, JobSet, KubeRay, Argo Workflows and peers;
4. **L4 Inference serving** — vLLM, SGLang, KServe, Gateway API Inference Extension, llm-d and peers;
5. **L5 Data & storage** — Fluid, JuiceFS, 3FS, MinIO, Ceph and peers;
6. **L6 High-speed network** — Multus, SR-IOV, RDMA, Cilium and peers;
7. **L7 Platform, observability + GitOps** — Prometheus, Grafana, DCGM Exporter, Argo CD, Flux, Karmada and peers.

Click a layer card to focus on it, or choose **All** to browse by layer. Search by component, org or description, and filter by status or **Must know**.

### Component status

Cards use only three statuses, so "unknown" never turns into "missing":

| Status | Meaning | What to do |
| --- | --- | --- |
| Detected | Clear runtime evidence was found | Check the evidence line for namespace, workload and ready replicas |
| Not found | The scan completed but matched no signature | If it is truly absent, review the Atlas topic; if deployed another way, trust the cluster |
| Needs check | No reliable automatic rule exists, or part of the scan failed | Read the manual hint or open the topic link |

A detected workload with unavailable replicas is additionally marked **Replicas not ready**.

### Capabilities to consider next

Missing must-know components are rolled up per layer with links to the corresponding Atlas topic. This is a **review entry point**, not a mandatory install list: an inference-only cluster does not need training orchestration components just to raise coverage.

## How detection works

A scan reads only the following cluster data; it grows linearly with workloads and never lists pods:

| Source | Purpose |
| --- | --- |
| CRD names and API groups | Identify operator/CRD components such as Kueue, Volcano, Kubeflow, KServe, Argo CD, Flux and Karmada |
| Deployment / DaemonSet / StatefulSet names, namespaces and images | Identify GPU Operator, DCGM Exporter, vLLM, SGLang, Prometheus, Grafana and peers |
| Node `status.allocatable` resources and labels | Identify `nvidia.com/gpu`, `amd.com/gpu`, Ascend resources, MIG labels, RDMA resources and more |
| `CSIDriver` objects | Check whether CSI drivers exist |
| Configured Prometheus integration in KubeOsprey | Evidence that Prometheus is integrated |

### Boundaries and known limits

- **Not a full runtime scan**: to stay lightweight on 1,000-node clusters, it does not list every pod or inspect container processes or GPU hardware. A component running only as a bare or static pod may be missed.
- **Heuristics can both over- and under-match**: rules use workload names, images, CRDs and node labels, while components can be deployed in many ways (externally hosted Prometheus, unusually named vLLM workloads). "Not found" therefore does not prove "not installed", and "Needs check" explicitly calls out components requiring a human look.
- **Failures degrade explicitly**: if CRD, workload or node reads fail, the response sets `partial: true` and adds `notes`; unmatched components then return `unknown` instead of a false "Not found".
- **Read-only and offline**: detection only calls the cluster API and an already configured Prometheus; the Atlas catalog is embedded in the binary and no request is made to the Atlas site at runtime. Outbound links only open when you click them.

## Using it for landing decisions

Do not install all 69 components. Work backwards from "can we keep the GPUs busy and produce tokens reliably":

1. **Start with L1**: if nodes advertise GPUs without GPU Operator / Device Plugin / DCGM Exporter, fix discovery and metrics first;
2. **Then L2**: when many users share few cards or training jobs need gang admission, evaluate Kueue, Volcano or KAI for quota and queue visibility;
3. **Pick L3 or L4 by workload**: training clusters need Kubeflow Trainer / JobSet / KubeRay; inference clusters need vLLM / SGLang, KServe or Gateway API Inference Extension;
4. **Close with L7 and L6**: Prometheus, Grafana, DCGM, Argo CD / Flux determine whether you can see faults and roll back changes; go deep on RDMA / Multus / SR-IOV for multi-node training;
5. **Choose L5 by data path**: object storage, caches and model registries should fit your existing environment rather than duplicate it to fill the map.

Start every step from the selection tables and production pitfalls in the Atlas topics, then verify against the landing map.

## Division of labour

| Page | Question it answers | Relation to the landing map |
| --- | --- | --- |
| GPU & Accelerators (`/gpu`) | Which card a pod holds, GPU node health, where queued work is stuck | Deep dive for L1/L2; the landing map shows the full-stack position and gaps |
| Karmada read-only view (`/karmada`) | Multi-cluster control plane and propagation status | L7 multi-cluster governance; the landing map only checks installation |
| AI Infra Map (`/ai-infra`) | What is installed across the 7 layers, what is missing, where to learn | Full-stack index and landing assessment entry point |

## HTTP API

Both endpoints require login and follow the same cluster authorization model as other cluster APIs:

```bash
# Embedded Atlas catalog (no cluster access)
curl -s -b cookie.txt https://kube-osprey.example.com/api/v1/ai-infra/catalog

# Live stack detection for the current cluster
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/ai-infra/stack
```

`/api/v1/ai-infra/stack` response (excerpt):

```json
{
  "catalogVersion": "2026-12-17",
  "atlasUrl": "https://fadewalk.github.io/ai-infra-atlas/",
  "cluster": "prod",
  "partial": false,
  "summary": {
    "total": 69,
    "detected": 8,
    "notFound": 41,
    "unknown": 20,
    "hotTotal": 39,
    "hotDetected": 6,
    "layersCovered": 4,
    "gpuNodes": 16,
    "nodes": 120,
    "workloads": 420,
    "crds": 85,
    "gpuResources": 128
  },
  "layers": [
    {
      "id": "L1",
      "name": "算力与设备",
      "total": 10,
      "detected": 3,
      "hotTotal": 8,
      "hotDetected": 2,
      "components": [
        {
          "id": "gpu-operator",
          "name": "NVIDIA GPU Operator",
          "status": "detected",
          "health": "healthy",
          "evidence": [
            { "kind": "Deployment", "namespace": "gpu-operator", "name": "gpu-operator", "detail": "1/1 ready" }
          ]
        }
      ]
    }
  ],
  "recommendations": [
    {
      "layer": "L1",
      "layerName": "算力与设备",
      "title": "L1 算力与设备：5 个重点组件尚未检测到",
      "detail": "按 Atlas 专题评估是否需要落地：DCGM Exporter、MIG 硬件切分、……",
      "componentIds": ["dcgm", "mig"],
      "topicUrl": "https://fadewalk.github.io/ai-infra-atlas/gpu.html"
    }
  ]
}
```

Refer to the live API response for the complete schema.

## Syncing the catalog

The embedded snapshot lives in `pkg/atlas/catalog.json` and is extracted from `window.ATLAS_DATA` on the [ai-infra-atlas](https://github.com/fadewalk/ai-infra-atlas) home page. After Atlas updates, run from the repository root:

```bash
node scripts/sync-ai-infra-atlas.mjs ../ai-infra-atlas/index.html
```

Then rebuild KubeOsprey and make sure `pkg/atlas/detect_test.go` passes. Detection rules live in `pkg/atlas/detect.go`; add rules and tests together when a component gains a reliable runtime signature.

## Plugin

Plugin source lives in `plugins/ai-infra-atlas` and reuses `GET /api/v1/ai-infra/stack`:

```bash
cd plugins/ai-infra-atlas
pnpm install
pnpm run build
pnpm run pack
```

Upload the generated or release-downloaded `kube-osprey-ai-infra-atlas-0.1.0.tar.gz` via **Plugin Management → Install from file**. The plugin is frontend-only and expects the host to expose `/api/v1/ai-infra/stack`.

## Related reading

- [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/)
- [GPU and Accelerators](./gpu.md)
- [Karmada read-only view](./karmada.md)
- [Differences from Kite](./differences.md)