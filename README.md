<div align="center">

**English** · [简体中文](./README_zh.md)

<img src="./assets/logo.png" alt="KubeOsprey logo" width="120">

# KubeOsprey

**One lightweight, cloud-native, AI-native console for all your clusters.**

KubeOsprey is a lightweight, single-binary Kubernetes workspace for multi-cluster operations, observability, access control, and AI-assisted troubleshooting.

[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg?style=flat-square)](LICENSE)

[![Upstream](https://img.shields.io/badge/fork%20of-Kite-blue?style=flat-square)](https://github.com/kite-org/kite)

</div>

<img width="1600" alt="KubeOsprey overview" src="./assets/screenshot-overview.png" />

> [!NOTE]
> KubeOsprey is an independently maintained fork of [Kite](https://github.com/kite-org/kite) (Apache-2.0). It has diverged from upstream and is developed separately; changes are not contributed back. KubeOsprey is an independent community project and is not affiliated with or endorsed by the Kubernetes project or the CNCF. See [NOTICE](NOTICE) for the attribution and modification summary.

## Why KubeOsprey

### Observe

- Monitor CPU, memory, and network usage with per-cluster Prometheus integrations.
- Stream and filter pod logs, then inspect events, conditions, and related resources in context.
- See [which pod holds which accelerator card](https://fadewalk.github.io/kube-osprey/guide/gpu), why a GPU node was pulled out of rotation, and where queued GPU pods are stuck.
- Map the 7-layer [AI Infra Atlas](https://fadewalk.github.io/kube-osprey/guide/ai-infra-atlas) onto what is actually installed in each cluster — with runtime evidence, gaps and links to learning material.

### Operate

- Manage core Kubernetes resources, CRDs, and Helm releases across multiple clusters.
- Edit live YAML, scale or restart workloads, and use browser-based pod, node, and kubectl terminals.
- Find resources with global search and access pods or services through the built-in Kube Proxy.
- Inspect Karmada [member clusters, resource bindings and Work status](https://fadewalk.github.io/kube-osprey/guide/karmada) in a read-only view.

### Govern

- Support OAuth, LDAP, local accounts, MFA, and passkey login.
- Control access with RBAC and per-cluster permissions, backed by audit logs for resource changes.

### Work with AI

- Inspect resources, logs, and Prometheus metrics with the built-in AI assistant.
- Review and confirm write operations before execution; the assistant respects the current user's RBAC permissions.
- Connect Claude Code, Cursor, or any MCP client to the built-in [MCP server](https://fadewalk.github.io/kube-osprey/guide/mcp-server); agent write operations are held as [change plans](https://fadewalk.github.io/kube-osprey/guide/change-plans) until a human approves them.

## Quick Start

### Build from Source

Building KubeOsprey requires Go 1.27, Node.js `^20.19.0` or `>=22.12.0`, pnpm, and Make.

```bash
git clone https://github.com/fadewalk/kube-osprey.git
cd kube-osprey
make deps
make build
./kube-osprey
```

### Install a Release

Every tagged release publishes a container image, an OCI Helm chart, and standalone binaries (Linux, macOS, Windows) on the [Releases](https://github.com/fadewalk/kube-osprey/releases) page. Installing under the release name `kube-osprey` names every deployed resource `kube-osprey`.

```bash
helm install kube-osprey oci://ghcr.io/fadewalk/charts/kube-osprey \
  --namespace kube-osprey-system \
  --create-namespace
```

```bash
mkdir -p data
[ -f data/encrypt.key ] || openssl rand -hex 32 > data/encrypt.key
docker run -d --name kube-osprey \
  -p 8080:8080 \
  -v "$(pwd)/data:/data" \
  -e DB_DSN=/data/db.sqlite \
  -e KUBE_OSPREY_ENCRYPT_KEY="$(cat data/encrypt.key)" \
  ghcr.io/fadewalk/kube-osprey:latest
```

> [!IMPORTANT]
> The default chart values are intended for evaluation. Before using it in production, enable persistent storage or configure an external database, pin `encryptKey` instead of relying on the generated one, and review the chart's cluster-wide RBAC permissions. KubeOsprey refuses to start with the upstream default encryption key or one shorter than 32 characters. See the upstream [installation guide](https://fadewalk.github.io/kube-osprey/guide/installation) and [chart values](https://fadewalk.github.io/kube-osprey/config/chart-values).

## Documentation

| Topic                                  | Guide                                                                                                                  |
| -------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| Getting started                        | [Installation](https://fadewalk.github.io/kube-osprey/guide/installation) · [Quickstart](https://fadewalk.github.io/kube-osprey/guide/quickstart) |
| How it differs from Kite               | [Differences](https://fadewalk.github.io/kube-osprey/guide/differences) |
| Users, authentication, and permissions | [User management](https://fadewalk.github.io/kube-osprey/config/user-management) · [RBAC](https://fadewalk.github.io/kube-osprey/config/rbac-config)                    |
| Monitoring                             | [Prometheus setup](https://fadewalk.github.io/kube-osprey/config/prometheus-setup) · [Alert Center](https://fadewalk.github.io/kube-osprey/guide/alert-center) · [Health diagnostics](https://fadewalk.github.io/kube-osprey/guide/health-diagnostics)                                 |
| Accelerators                           | [GPU and accelerators](https://fadewalk.github.io/kube-osprey/guide/gpu)                                                                                                                                                                                                                     |
| Operations                             | [Helm management](https://fadewalk.github.io/kube-osprey/guide/helm-management) · [Cluster Agent](https://fadewalk.github.io/kube-osprey/guide/cluster-agent) · [Batch operations](https://fadewalk.github.io/kube-osprey/guide/batch-operations) · [Karmada view](https://fadewalk.github.io/kube-osprey/guide/karmada)                                            |
| Change management                      | [Change plans](https://fadewalk.github.io/kube-osprey/guide/change-plans) · [Notification channels](https://fadewalk.github.io/kube-osprey/config/notification-channels)                                                                                              |
| Scale & search                        | [Resource sync](https://fadewalk.github.io/kube-osprey/guide/resource-sync) · [Global search](https://fadewalk.github.io/kube-osprey/guide/global-search)                                                                                                            |
| AI                                     | [AI assistant](https://fadewalk.github.io/kube-osprey/guide/ai-assistant) · [MCP server](https://fadewalk.github.io/kube-osprey/guide/mcp-server)                                                                           |
| API                                    | [API documentation](https://fadewalk.github.io/kube-osprey/api/authentication)                                                                      |

## License

KubeOsprey is licensed under the [Apache License 2.0](LICENSE), inherited from Kite.
