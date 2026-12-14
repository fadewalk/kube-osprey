# Node Pools

Node pools split the machines in a cluster into logical groups — production, staging, GPU, edge — so workloads can pin their scheduling scope with a `nodeSelector`. A pool is a single node label: no CRD, no extra controller.

## How it works

KubeOsprey uses one fixed node label:

```
kite.io/node-pool: <pool-name>
```

- A node belongs to one pool at a time; reassigning it overwrites the label.
- Nodes without the label are grouped as **unassigned**, represented by the reserved value `__unassigned__`. That value is computed for the view only — it is never written back to the cluster and cannot be used to create or rename a pool.
- A pool is not an API object, just an aggregate view over the label. Deleting a pool removes the label from its nodes.

## Name rules

- Lowercase letters, digits and hyphens
- Must start and end with a letter or digit
- At most 63 characters
- The reserved value `__unassigned__` is rejected

## In the console

Go to **Settings → Node Pools**.

The page aggregates node count, ready count, total CPU and memory, Pod capacity and kubelet versions per pool. Unassigned nodes get their own read-only card. Creating a pool asks for a name and a node selection; duplicate names are rejected.

## Pinning workloads to a pool

```yaml
spec:
  template:
    spec:
      nodeSelector:
        kite.io/node-pool: gpu-a100
```

The same works for a DaemonSet, but note that adding a `nodeSelector` stops the DaemonSet from running on nodes outside the pool.

## Things to keep in mind

- Deleting a pool only removes labels. Running Pods are not evicted; they reschedule under the new `nodeSelector` result the next time they are scheduled.
- Pools do not change cluster membership and do not affect cordon / drain.
- Editing the label directly with kubectl works too — the console reprojects from labels.

## API

| Method | Path                       | Description                        |
| ------ | -------------------------- | ---------------------------------- |
| GET    | `/api/v1/node-pools/`      | List pools and unassigned nodes    |
| GET    | `/api/v1/node-pools/nodes` | List assignable nodes              |
| POST   | `/api/v1/node-pools/`      | Create a pool and bind nodes       |
| PATCH  | `/api/v1/node-pools/:name` | Change a pool's node membership    |
| DELETE | `/api/v1/node-pools/:name` | Delete a pool (removes the label)  |

All of these require the admin role.