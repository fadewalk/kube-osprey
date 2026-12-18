<div align="center">

[English](./README.md) · **简体中文**

<img src="./assets/logo.png" alt="KubeOsprey Logo" width="120">

# KubeOsprey

**AI 原生 SRE 与轻量 GPU 运维工作台，一个单二进制搞定。**

KubeOsprey 是一个单二进制的 AI 原生运维工作台：以标准 Kubernetes 控制台为底座，叠加无侵入的 GPU 算力洞察与浪费识别、训练/推理跨层故障诊断，以及受 RBAC 与人工审批 ChangePlan 约束的安全 MCP/AI 网关。无需重型调度器、无需侵入式组件，一个二进制开箱即用。

[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg?style=flat-square)](LICENSE)

</div>

<img width="1600" alt="KubeOsprey 概览" src="./assets/screenshot-overview.png" />

> [!NOTE]
> KubeOsprey 是 [Kite](https://github.com/kite-org/kite)（Apache-2.0）的独立维护 fork：已与上游彻底分叉，独立发展、不再与上游同步，也不向上游回传改动。KubeOsprey 是独立的社区项目，与 Kubernetes 项目及 CNCF 无隶属或背书关系。归属与修改说明见 [NOTICE](NOTICE)。

## 为什么选择 KubeOsprey

KubeOsprey 把标准 Kubernetes 控制台升级为面向 GPU 集群的 [AI 原生运维工作台](./PRODUCT-SPEC.md)，围绕三大支柱构建：

### GPU 算力洞察与 FinOps

- 查看[哪个 Pod 占着哪张加速卡](https://fadewalk.github.io/kube-osprey/guide/gpu)，把每一张卡归属到具体工作负载、团队或任务，并核算 GPU 成本分摊——全程只走 Kubernetes API，不向集群注入任何 Agent 或 DaemonSet。
- 识别整卡闲置、低效占卡、排队卡住的 GPU Pod 与被摘除的 GPU 节点；Prometheus 或 DCGM Exporter 缺失时自动优雅降级，不影响其余能力。

### AI SRE：训练与推理诊断

- 关联 K8s 事件、Pod 日志指纹、DCGM 指标与调度器队列，端到端诊断 GPU 故障。
- 对 NVIDIA Xid 错误分级、定位 NCCL Slow-Rank 与卡死、排查 vLLM/SGLang 推理健康度与 OOM 问题。
- 诊断结论可一键生成待审批的[变更计划](https://fadewalk.github.io/kube-osprey/guide/change-plans)，而不是一条有风险的命令。

### 安全 Agentic Ops 网关

- Claude Code、Cursor 等 MCP 客户端可接入内置 [MCP 服务器](https://fadewalk.github.io/kube-osprey/guide/mcp-server)；工具默认只读，一切写操作都以[变更计划](https://fadewalk.github.io/kube-osprey/guide/change-plans)形式挂起，经人工批准后才执行。
- 所有 AI 动作遵循当前用户的 RBAC 权限，附带变更影响面分析并全量审计。

### Kubernetes 控制台底座

- 跨集群管理核心资源、CRD 与 Helm Release；实时查看并过滤日志；使用面向 Pod、Node 和 kubectl 的 Web 终端；通过全局搜索定位资源，或使用内置 Kube Proxy 直接访问 Pod 和 Service。
- 基于各集群独立 Prometheus 的监控、[告警中心](https://fadewalk.github.io/kube-osprey/guide/alert-center)与[健康诊断](https://fadewalk.github.io/kube-osprey/guide/health-diagnostics)。
- 支持 OAuth、LDAP、本地账户、MFA 和 Passkey 登录；RBAC + 集群级权限控制操作范围，并用审计日志追踪资源变更。

> [!IMPORTANT]
> 单二进制、单 Chart：KubeOsprey 不依赖 Karmada/Volcano/HAMi 类调度器，也不向用户集群注入组件。观测全程通过 Kubernetes API 只读完成，需要时可选用 [Cluster Agent](https://fadewalk.github.io/kube-osprey/guide/cluster-agent) 反向隧道。产品路线与架构红线见 [PRODUCT-SPEC.md](./PRODUCT-SPEC.md)。

## 快速开始

### 从源码构建

构建 KubeOsprey 需要 Go 1.27、Node.js `^20.19.0` 或 `>=22.12.0`、pnpm 和 Make。

```bash
git clone https://github.com/fadewalk/kube-osprey.git
cd kube-osprey
make deps
make build
./kube-osprey
```

### 安装发行版

每个 tag 版本都会在 [Releases](https://github.com/fadewalk/kube-osprey/releases) 页面发布容器镜像、OCI Helm Chart 以及 Linux / macOS / Windows 独立二进制。使用 release 名 `kube-osprey` 安装时，部署出来的所有资源统一命名为 `kube-osprey`。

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
> Chart 默认值仅适合快速体验。用于生产环境前，请启用持久化存储或配置外部数据库、显式固定 `encryptKey` 而不要依赖自动生成的值，并检查 Chart 创建的集群级 RBAC 权限。KubeOsprey 会拒绝使用上游默认加密密钥或短于 32 个字符的密钥启动。详见[安装指南](https://fadewalk.github.io/kube-osprey/guide/installation)和 [Chart Values](https://fadewalk.github.io/kube-osprey/config/chart-values)。

## 文档

| 主题             | 指南                                                                                                                        |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| 产品规格与路线   | [PRODUCT-SPEC.md](./PRODUCT-SPEC.md) |
| 快速上手         | [安装指南](https://fadewalk.github.io/kube-osprey/guide/installation) · [快速上手](https://fadewalk.github.io/kube-osprey/guide/quickstart) |
| 项目定位          | [定位与边界](https://fadewalk.github.io/kube-osprey/guide/differences) |
| 用户、认证和权限 | [用户管理](https://fadewalk.github.io/kube-osprey/config/user-management) · [RBAC](https://fadewalk.github.io/kube-osprey/config/rbac-config)                     |
| 监控             | [Prometheus 配置](https://fadewalk.github.io/kube-osprey/config/prometheus-setup) · [告警中心](https://fadewalk.github.io/kube-osprey/guide/alert-center) · [健康诊断](https://fadewalk.github.io/kube-osprey/guide/health-diagnostics)                                  |
| GPU 与加速器      | [GPU 与加速器](https://fadewalk.github.io/kube-osprey/guide/gpu) · [AI Infra Atlas 与 KubeOsprey](https://fadewalk.github.io/kube-osprey/guide/ai-infra-atlas) |
| 运维             | [Helm 管理](https://fadewalk.github.io/kube-osprey/guide/helm-management) · [Cluster Agent](https://fadewalk.github.io/kube-osprey/guide/cluster-agent) · [批量运维](https://fadewalk.github.io/kube-osprey/guide/batch-operations)                            |
| 变更管理         | [变更计划](https://fadewalk.github.io/kube-osprey/guide/change-plans) · [通知渠道](https://fadewalk.github.io/kube-osprey/config/notification-channels)                                                                                            |
| 规模与搜索       | [资源同步](https://fadewalk.github.io/kube-osprey/guide/resource-sync) · [全局搜索](https://fadewalk.github.io/kube-osprey/guide/global-search)                                                                                                                   |
| AI               | [AI 助手](https://fadewalk.github.io/kube-osprey/guide/ai-assistant) · [MCP 服务器](https://fadewalk.github.io/kube-osprey/guide/mcp-server)                                                                             |
| API              | [API 文档](https://fadewalk.github.io/kube-osprey/api/authentication)                                                                            |

## 许可证

KubeOsprey 基于 [Apache License 2.0](LICENSE) 发布，许可继承自 Kite。
