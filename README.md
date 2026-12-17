<div align="center">

**English** · [简体中文](./README_zh.md)

<img src="./assets/logo.png" alt="KubeOsprey logo" width="120">

# KubeOsprey

**AI-Native SRE & Lightweight GPU Ops — one single binary.**

KubeOsprey is a single-binary AI-native operations workspace: a standard Kubernetes console as the base, plus non-invasive GPU fleet insight and waste detection, cross-layer fault diagnosis for training and inference workloads, and a secure MCP/AI gateway constrained by RBAC and human-approved change plans. No heavy schedulers, no intrusive agents — one binary and you are up and running.

[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg?style=flat-square)](LICENSE)

</div>

<img width="1600" alt="KubeOsprey overview" src="./assets/screenshot-overview.png" />

> [!NOTE]
> KubeOsprey is an independently maintained fork of [Kite](https://github.com/kite-org/kite) (Apache-2.0). It has fully diverged from upstream: it is developed separately and no longer synced with upstream; changes are not contributed back. KubeOsprey is an independent community project and is not affiliated with or endorsed by the Kubernetes project or the CNCF. See [NOTICE](NOTICE) for the attribution and modification summary.

## Why KubeOsprey

KubeOsprey turns a standard Kubernetes console into an [AI-native ops workspace](./PRODUCT-SPEC.md) for GPU fleets, built on three pillars:

### GPU Fleet Insight & FinOps

- See [which pod holds which accelerator card](https://fadewalk.github.io/kube-osprey/guide/gpu), attribute every card to a workload, team, or job, and track GPU cost allocation — all through the Kubernetes API, with no agents or DaemonSets injected into your clusters.
- Spot idle and underutilized GPUs, stuck GPU pods, and nodes pulled out of rotation. When Prometheus or DCGM Exporter is missing, KubeOsprey degrades gracefully instead of breaking.

### AI SRE for Training & Inference

- Correlate K8s events, pod log fingerprints, DCGM metrics, and scheduler queues to diagnose GPU failures end to end.
- Classify NVIDIA Xid errors, locate NCCL slow ranks and hangs, and triage vLLM/SGLang inference health and OOM issues.
- Turn a diagnosis into an approvable [change plan](https://fadewalk.github.io/kube-osprey/guide/change-plans) instead of a risky one-liner.

### Secure Agentic Ops Gateway

- Connect Claude Code, Cursor, or any MCP client to the built-in [MCP server](https://fadewalk.github.io/kube-osprey/guide/mcp-server). Tools are read-only by default; every write becomes a [change plan](https://fadewalk.github.io/kube-osprey/guide/change-plans) that a human approves first.
- Every AI action runs under the current user's RBAC permissions, with blast-radius analysis and full audit logs.

### A Kubernetes Console as the Base

- Manage core resources, CRDs, and Helm releases across clusters; stream and filter logs; use browser-based pod, node, and kubectl terminals; find anything with global search and reach pods or services through the built-in Kube Proxy.
- Monitor with per-cluster Prometheus integrations, the [Alert Center](https://fadewalk.github.io/kube-osprey/guide/alert-center), and [health diagnostics](https://fadewalk.github.io/kube-osprey/guide/health-diagnostics).
- Log in with OAuth, LDAP, local accounts, MFA, or passkeys; control access with RBAC and per-cluster permissions backed by audit logs.

> [!IMPORTANT]
> Single binary, single chart: KubeOsprey requires no Karmada/Volcano/HAMi-style schedulers and injects no components into your clusters. Observability is read-only through the Kubernetes API, with an optional [Cluster Agent](https://fadewalk.github.io/kube-osprey/guide/cluster-agent) reverse tunnel when you need one. The product roadmap and architecture guardrails live in [PRODUCT-SPEC.md](./PRODUCT-SPEC.md).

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
| Product spec & roadmap                 | [PRODUCT-SPEC.md](./PRODUCT-SPEC.md)                                                                                   |
| Getting started                        | [Installation](https://fadewalk.github.io/kube-osprey/guide/installation) · [Quickstart](https://fadewalk.github.io/kube-osprey/guide/quickstart) |
| Project positioning                    | [Scope & positioning](https://fadewalk.github.io/kube-osprey/guide/differences) |
| Users, authentication, and permissions | [User management](https://fadewalk.github.io/kube-osprey/config/user-management) · [RBAC](https://fadewalk.github.io/kube-osprey/config/rbac-config)                    |
| Monitoring                             | [Prometheus setup](https://fadewalk.github.io/kube-osprey/config/prometheus-setup) · [Alert Center](https://fadewalk.github.io/kube-osprey/guide/alert-center) · [Health diagnostics](https://fadewalk.github.io/kube-osprey/guide/health-diagnostics)                                 |
| Accelerators                           | [GPU and accelerators](https://fadewalk.github.io/kube-osprey/guide/gpu) · [AI Infra Atlas and KubeOsprey](https://fadewalk.github.io/kube-osprey/guide/ai-infra-atlas) |
| Operations                             | [Helm management](https://fadewalk.github.io/kube-osprey/guide/helm-management) · [Cluster Agent](https://fadewalk.github.io/kube-osprey/guide/cluster-agent) · [Batch operations](https://fadewalk.github.io/kube-osprey/guide/batch-operations)                                           |
| Change management                      | [Change plans](https://fadewalk.github.io/kube-osprey/guide/change-plans) · [Notification channels](https://fadewalk.github.io/kube-osprey/config/notification-channels)                                                                                              |
| Scale & search                         | [Resource sync](https://fadewalk.github.io/kube-osprey/guide/resource-sync) · [Global search](https://fadewalk.github.io/kube-osprey/guide/global-search)                                                                                                            |
| AI                                     | [AI assistant](https://fadewalk.github.io/kube-osprey/guide/ai-assistant) · [MCP server](https://fadewalk.github.io/kube-osprey/guide/mcp-server)                                                                           |
| API                                    | [API documentation](https://fadewalk.github.io/kube-osprey/api/authentication)                                                                      |

## License

KubeOsprey is licensed under the [Apache License 2.0](LICENSE), inherited from Kite.
