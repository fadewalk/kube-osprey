# Quickstart

This page takes you from "installed" to "actually working": create the admin account, connect your first cluster, and learn your way around the console. For installation options see the [installation guide](./installation).

## Step 1: Create the admin account

The first visit to `http://<your-host>:8080` redirects to `/setup`, which does two things:

1. Creates the administrator account (username + password). This account holds every permission.
2. Optionally connects the first cluster — you can paste a kubeconfig here or skip it and add clusters after logging in.

::: tip
If other people will use this instance, create their accounts under Settings → Users right away instead of sharing the admin login.
:::

## Step 2: Connect a cluster

Clusters → New Cluster offers three ways in:

| Method | Use when | What you need |
| --- | --- | --- |
| Direct (kubeconfig) | The cluster's API server is reachable from KubeOsprey | A working kubeconfig |
| Import | Onboarding several clusters at once | A merged kubeconfig file |
| Cluster Agent | The cluster is on a private network and the API server is not reachable | Apply a manifest inside that cluster |

For the direct method, paste the whole kubeconfig and give it a name; credentials are encrypted and stored in the database. The cluster list shows connection state and version, and each cluster's settings let you attach Prometheus and AlertManager URLs.

::: warning
If the kubeconfig points at `127.0.0.1` or a container-internal address, KubeOsprey cannot reach it — it runs inside a container, so that address refers to the container itself. Use an address the cluster exposes to the network.
:::

## Step 3: Find your way around

The sidebar groups pages by purpose:

- **Overview / Multi-Cluster**: single-cluster and fleet-wide summaries
- **Applications**: Helm releases, PromQL Explorer, Alert Center, Log Center, Health Diagnostics, Change Plans, Topology, App Catalog
- **Workloads**: Pods, Deployments, StatefulSets, DaemonSets, Jobs, CronJobs, ReplicaSets, Image Versions
- **Networking**: Services, Ingresses, Gateway API resources

Three things at the top are worth remembering:

- **Cluster switcher**: every workload page follows the selected cluster
- **Global search (⌘K / Ctrl+K)**: jump straight to a resource by name, kind, or namespace
- **Command palette**: create, import, refresh — all in one place

## What you will do every day

**Figure out why a pod is failing**: open the pod detail to see events, the condition timeline, and container states; logs and a terminal are one click away.

**Edit YAML**: any resource detail page edits YAML. Saves go through a merge patch, so a stale `resourceVersion` no longer bounces you back to redo the whole edit.

**Batch operations**: select several workloads in a list and scale, change images, or restart them together. Every batch produces a change plan for review first.

**Check history**: the History tab on a resource shows how it changed over time — useful when something broke after an edit.

**Watch the fleet**: the Multi-Cluster page puts nodes, pods, and health scores for every cluster side by side, which is what you want on an on-call morning.

## Next steps

- [Monitoring](./monitoring): hook up Prometheus for CPU/memory/network trends and PVC usage
- [Log Center](./log-center): query logs across pods
- [Change Plans](./change-plans): put dangerous operations behind approval
- [RBAC](../config/rbac-config): hand out permissions by role
- [Security hardening](../config/security-hardening): read before going to production