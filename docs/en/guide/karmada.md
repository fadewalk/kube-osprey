# Karmada (read-only)

KubeOsprey can read the Karmada control-plane objects in the current cluster and show member cluster health, resource propagation results and Work status on one page. It is **read-only**: it never takes part in Karmada scheduling, propagation or failover, and complements the Karmada control plane.

## Prerequisites

- Select the cluster that runs the Karmada control plane (the host cluster, where `cluster.karmada.io` and `work.karmada.io` CRDs exist).
- The credentials KubeOsprey uses for that cluster must be able to list `clusters` in `cluster.karmada.io` and `resourcebindings`, `clusterresourcebindings`, `works` in `work.karmada.io`.
- A cluster without Karmada shows "Karmada is not installed" with a note instead of an error.

## What the page shows

### Member clusters

Read from each Karmada `Cluster` object:

- **Ready condition**: `True` / `False` / `Unknown`, plus `reason`, `message` and last transition time; unhealthy clusters sort first.
- **Basics**: sync mode (Push / Pull), Kubernetes version, total and ready nodes (`status.nodeSummary`), and age.
- **Taints**: `spec.taints` entries with key, value and effect.

### Resource propagation

Aggregates `ResourceBinding` (namespaced) and `ClusterResourceBinding` (cluster-scoped):

- The resource template's `apiVersion` / `kind` / `name` / `namespace`.
- Target clusters with each cluster's `applied` status and `appliedMessage`.
- Overall state: **Pending** (`Scheduled=False`), **Failed** (`FullyApplied=False` with a failure reason), **Applying**, or **Applied**.
- Filter by resource, namespace or cluster; shows at most the first 200 bindings and notes when truncated.

### Work objects

Lists `Work` objects in `work.karmada.io`:

- Namespace, name and age.
- Source `ResourceBinding` (from the `resourcebinding.karmada.io/name` and `resourcebinding.karmada.io/namespace` labels).
- Manifest count (`spec.manifests`).
- `Applied` / `Available` conditions and failure messages.
- Shows at most the first 200 works and notes when truncated.

## API

| Endpoint | Description |
| --- | --- |
| `GET /api/v1/karmada/overview` | Returns `{available, version, summary, clusters, bindings, works, notes}` for the current cluster, using the same cluster access check as the rest of the API |

When Karmada is not installed it returns HTTP 200 with `available: false` and explanatory `notes`.

## Plugin

The same page is available as a frontend-only plugin under `plugins/karmada/`:

```sh
cd plugins/karmada
pnpm install
pnpm run build
pnpm run pack   # produces kube-osprey-karmada-0.1.0.tar.gz
```

Upload it through **Plugins → Install from file** and enable it; **Karmada** appears under the Applications group. The plugin calls the same `/api/v1/karmada/overview` endpoint, so the backend must include it (v0.19.4 or later).

## Boundaries

- It never creates, modifies or deletes Karmada objects, including `ResourceBinding`, `Work` and `Cluster`.
- It never triggers scheduling, replica rebalancing, cluster eviction or failover.
- It does not provide `PropagationPolicy` / `OverridePolicy` editing; the read-only view focuses on what the control plane actually did.