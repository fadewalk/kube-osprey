# AI Infra Atlas and KubeOsprey

[AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) is a cloud-native AI infrastructure map from GPU to Token, organized into **7 layers and 69 components** covering compute, scheduling, training, inference, data, networking, and platform observability/GitOps.

The map lives in the documentation to answer "what is a complete AI Infra stack made of, and why does each layer matter". The KubeOsprey product itself stays focused on day-to-day operations features. This page explains **how the seven Atlas layers map to existing KubeOsprey capabilities, and how KubeOsprey strings those layers into one operable workflow**.

![AI Infra Atlas home](/screenshots/ai-infra-atlas.png)

[Open the interactive AI Infra Atlas ↗](https://fadewalk.github.io/ai-infra-atlas/)

## Map vs. workspace

| | Answers | Boundary |
| --- | --- | --- |
| **AI Infra Atlas (documentation map)** | Which components should exist, how to choose within each layer, and how they cooperate | A knowledge map and learning entry; does not connect to or change clusters |
| **KubeOsprey (operations workspace)** | How those components are actually running, where they are stuck, and how to diagnose and change them | A lightweight single-binary workspace; does not install components or take over scheduling/control planes |

KubeOsprey does not reimplement GPU Operator, HAMi, Kueue, Volcano, vLLM, Argo CD, or similar components. It brings the resources, states, events, metrics, and logs they produce into one place and connects them through resource relationships.

## Seven layers mapped to KubeOsprey features

| Atlas layer | What it solves | KubeOsprey capability | Related docs |
| --- | --- | --- | --- |
| **L1 Compute & devices** | How GPUs are discovered, partitioned, and allocated | The [GPU & Accelerators](./gpu) page shows node/card ownership, exact vs. inferred labels, health conditions written by components such as NVSentinel, and node taints; [Health Diagnostics](./health-diagnostics) checks NotReady nodes and pressure; [Monitoring](./monitoring) connects Prometheus/DCGM for utilization trends | [GPU & Accelerators](./gpu) · [Monitoring](./monitoring) |
| **L2 Queues & scheduling** | How jobs queue, gang-schedule, and preempt | Queue attribution and scheduling views on the GPU page read Kueue ClusterQueue/Workload and Volcano PodGroup, keeping the scheduler's original message; Pod events and workload status show whether a job is blocked on quota or gang scheduling | [GPU & Accelerators](./gpu) |
| **L3 Training orchestration** | Turn N Pods into a resumable job | The GPU page follows ownerReferences from a card to Job, JobSet, PyTorchJob, TFJob, RayCluster, RayJob, and other owners; [Batch Operations](./batch-operations) and workload pages show object status; [Log Center](./log-center) aggregates logs across Pods, and the [AI Assistant](./ai-assistant) helps troubleshoot | [GPU & Accelerators](./gpu) · [Log Center](./log-center) · [AI Assistant](./ai-assistant) |
| **L4 Inference serving** | Turn weights into an online service | Unified views for workloads, Services/Routes, and Gateway API resources; [Kube Proxy](./kube-proxy) reaches Pods/Services directly; [Monitoring](./monitoring), logs, and events locate service issues; inference workloads also get owner tracing (for example InferenceService) | [Kube Proxy](./kube-proxy) · [Monitoring](./monitoring) · [Logs](./logs) |
| **L5 Data & storage** | Where data, models, and checkpoints live | Resource views for PVCs, PVs, and StorageClasses; storage checks in [Health Diagnostics](./health-diagnostics) cover PVC binding and capacity; events and [Resource History](./resource-history) trace changes | [Health Diagnostics](./health-diagnostics) · [Resource History](./resource-history) |
| **L6 High-speed network** | How the data plane connects cards, nodes, and storage | Unified views for Nodes, Pods, Services, Ingresses, NetworkPolicies, and Gateway API resources; [Related Resources](./related-resources) and topology views connect dependencies, with logs and events for triage. Does not replace CNI, SR-IOV, or RDMA-specific diagnostics | [Related Resources](./related-resources) · [Log Center](./log-center) |
| **L7 Platform observability + GitOps** | Monitoring, delivery, multi-cluster, and governance | [Monitoring](./monitoring) and PromQL, [Alert Center](./alert-center), [Log Center](./log-center), [Health Diagnostics](./health-diagnostics), [AI Assistant](./ai-assistant); [Change Plans](./change-plans) and [Resource History](./resource-history) provide approval, rollback, and audit; the multi-cluster overview and [GPU fleet rollups](./gpu) cover cross-cluster state and distribution | [Monitoring](./monitoring) · [Alert Center](./alert-center) · [GPU & Accelerators](./gpu) |

## How KubeOsprey strings the map together

The map is layered, but real incidents cross layers. KubeOsprey connects them through four workflows:

### 1. One entry point for all clusters

- The multi-cluster overview shows each cluster's Ready condition, node/Pod scale, and cross-cluster workload distribution, putting unhealthy clusters first.
- Global search finds resources across clusters, so you first establish "which layer and which cluster".
- Cluster-scoped RBAC exposes the same workspace according to permissions without handing out kubeconfig per team.

### 2. Follow resource relationships across layers

KubeOsprey does more than list resources by Kind; it follows real relationships up and down:

- **Compute → workload**: Pod → ReplicaSet / Job / JobSet / PyTorchJob / TFJob / RayCluster / RayJob / InferenceService, tying a card directly to a training or inference job.
- **Scheduling → queue**: Pending Pod → Kueue Workload / ClusterQueue or Volcano PodGroup, distinguishing "no free GPUs", "quota not granted", and "gang not complete".
- **Workload → dependencies**: Pod → Service / Ingress / Gateway API → PVC / PV, with related resources and topology views for upstream/downstream context.
- **Node → failure signals**: Node resources, Conditions, and Taints combined with GPU resources reported by device plugins explain why a node is unschedulable or cordoned.

### 3. Troubleshoot in one context

- Metrics (Prometheus / DCGM), alerts (Alertmanager), events, and logs (single Pod and multi-Pod Log Center) share the same cluster context, with no copying resource names between tools.
- Health Diagnostics rolls node, workload, storage, and platform risks into a score and an actionable list.
- The built-in AI Assistant reads current resources, logs, and metrics under the current user's RBAC; MCP clients can use the same capabilities.

### 4. Close the loop with change governance

- Edit YAML, scale, restart, batch-update images, use Web Terminal, kubectl, and Kube Proxy for day-to-day operations.
- Sensitive changes go through **Change Plans**: writes triggered by AI or CI wait for human approval, and can be rolled back.
- **Resource History** tracks resource revisions; RBAC and audit logs record who changed what and when.
- The **multi-cluster overview and GPU fleet rollups** give one place to observe cross-cluster state and distribution results; GitOps controllers (Argo CD, Flux) and orchestration control planes like Karmada still own delivery, while KubeOsprey observes results, gates changes, and tracks history.

## Boundaries: what KubeOsprey does not do

- **The map is not a product menu**: the product UI only keeps usable features; the map and selection guidance stay in the docs.
- **No component installation**: KubeOsprey does not deploy GPU Operator, HAMi, Kueue, Volcano, vLLM, Argo CD, etc.
- **No scheduling or control-plane takeover**: it does not replace the Kubernetes scheduler, Kueue, Volcano, Karmada, or GitOps controllers.
- **No dedicated hardware diagnostics**: MIG partitioning, vGPU management, RDMA packet capture, and GPU reset remain with the specialized components/tools; KubeOsprey aggregates their resources and status into one view.

## Finding the docs from the product

The KubeOsprey login page footer, initialization page, and the avatar menu after sign-in include a **Documentation** link that opens this site. **AI Infra Atlas** in the docs navigation is this page; open [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) when you want the interactive landscape.