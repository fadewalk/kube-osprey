# Health Diagnostics

Health Diagnostics runs a set of built-in checks against a cluster and turns the results into a single health score with actionable findings. It answers the question "is this cluster healthy right now?" without writing your own queries.

![Health Diagnostics](/screenshots/health-diagnostics.png)

## What the report contains

- **Health score** — an overall 0–100 score derived from the check results.
- **Findings** — grouped into four categories, each with a severity (`critical`, `warning`, `info`), an occurrence count, and a sample:
  - `nodes` — NotReady nodes, resource pressure, and similar node-level issues.
  - `workloads` — failing or restarted pods, unavailable replicas.
  - `storage` — PVC binding and capacity problems.
  - `platform` — control plane and add-on health.
- **Control plane components** — ready/total counts for API server, scheduler, controller manager, and etcd.
- **Top consumers** — nodes and pods with the highest CPU and memory usage. This section is only shown when [Prometheus](../config/prometheus-setup) is enabled for the cluster.

## Multi-cluster overview

The overview page puts every cluster you can access on one screen. Besides node / pod / namespace / service counts, each cluster gets a **Ready health condition**:

| Status | Reason | Meaning |
| ------ | ------ | ------- |
| Ready (True) | `ClusterReady` | All nodes are ready |
| Ready (False, degraded) | `NodesNotReady` / `NoNodes` | Some nodes are not ready, or the cluster has no registered nodes |
| Ready (False, unreachable) | `ClusterUnreachable` / `ClusterAgentWaiting` / `ListFailed` | API server probe failed, Cluster Agent is not connected yet, or listing resources failed |

- Every refresh probes the API server directly via `/version` instead of relying on the informer cache, so a dead cluster no longer looks healthy with stale numbers.
- The condition carries `lastTransitionTime`, so the page shows "for X minutes/hours/days"; unhealthy clusters sort first and the header shows ready / degraded / unreachable counts.
- Clusters that never produced a client (connection refused, Cluster Agent still waiting) are listed too instead of disappearing from the overview.

### Cross-cluster workload distribution

At the bottom of the page, Deployments, StatefulSets and DaemonSets are aggregated by `namespace/name` across clusters with their ready/desired replicas:

- Green = ready, amber = partially ready, red = zero ready; workloads with issues sort first.
- Clicking a cluster chip switches to that cluster and opens the workload detail page.
- This is a read-only view: no cross-cluster scheduling or migration is performed.

## API

| Method | Path                            | Purpose                          |
| ------ | ------------------------------- | -------------------------------- |
| `GET`  | `/api/v1/health-report`         | Health report for one cluster    |
| `GET`  | `/api/v1/clusters/overview`     | Multi-cluster health conditions and scale |
| `GET`  | `/api/v1/clusters/workloads`    | Cross-cluster workload replica aggregation |

::: tip
Health checks are computed on request, not stored — every page load reflects the current state of the cluster.
:::
