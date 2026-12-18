# 什么是 KubeOsprey？

KubeOsprey 是面向平台团队的轻量、云原生、AI 原生开源 Kubernetes 工作空间，将多集群运维、可观测性、访问控制与 AI 辅助排障整合到同一个界面中。

![KubeOsprey 仪表盘展示集群健康状态、工作负载、事件和资源用量](/screenshots/overview.png)

## 从这里开始

::: tip 最快体验路径
使用 Helm 安装 KubeOsprey，首次访问时通过端口转发打开界面，然后连接集群内的 Kubernetes API。整个初始设置不需要提前准备 kubeconfig。
:::

1. [安装 KubeOsprey](./installation)，打开仪表盘后默认进入 AI SRE 运维总览。
2. 邀请团队前，先配置[用户](/config/user-management)和 [RBAC](/config/rbac-config)。
3. 需要集群指标时，再[连接 Prometheus](/config/prometheus-setup)。

## 找到对应指南

- **了解各组件如何协作：** [架构](./architecture)
- **查看 GPU 算力健康与排障入口：** [GPU 与加速卡](./gpu)
- **快速找到任意资源：** [全局搜索](./global-search)
- **了解工作负载及其依赖关系：** [相关资源](./related-resources)
- **排查正在运行的 Pod：** [日志](./logs)与 [Web 终端](./web-terminal)
- **一次聚合多个 Pod 的日志：** [日志中心](./log-center)
- **查看集群健康状态和用量：** [监控](./monitoring)
- **处理告警与静默：** [告警中心](./alert-center)
- **一眼评估集群健康度：** [健康诊断](./health-diagnostics)
- **理解 AI Infra Atlas 与产品的对应关系：** [AI Infra 地图与 KubeOsprey](./ai-infra-atlas)
- **批量编辑多个工作负载：** [批量运维](./batch-operations)
- **安装和管理应用：** [Helm 管理](./helm-management)
- **为敏感变更增加审批闸门：** [变更计划](./change-plans)
- **审查资源变更：** [资源历史](./resource-history)
- **使用 AI Agent 辅助排障：** [AI 助手](./ai-assistant)
- **连接私有或远程集群：** [KubeOsprey Cluster Agent](./cluster-agent)

## 平台能力概览

### 观察

通过实时 CPU、内存和网络图表、Pod 日志、事件与资源关系，从异常现象快速定位所需上下文。[日志中心](./log-center)聚合多 Pod 日志，[告警中心](./alert-center)呈现 Alertmanager 告警，[健康诊断](./health-diagnostics)为每个集群给出健康评分。

### 运维

创建和编辑 Kubernetes 资源、管理 Helm Release、打开 Pod 与 Node 终端、运行 kubectl，并通过 Kube Proxy 访问工作负载。[批量运维](./batch-operations)一次对多个工作负载执行改镜像、重启与伸缩，[变更计划](./change-plans)为 AI 与 CI 触发的变更加上人工审批闸门并支持回滚。

### 治理

使用 OAuth、MFA、Passkey、用户管理、RBAC、角色映射和审计日志，统一管理多集群中的团队访问。角色授权支持过期时间，密码策略与强制改密保障本地账号安全。

## KubeOsprey 适合什么场景

KubeOsprey 的定位是**轻量、云原生、AI 原生的多集群运维工作台**：单二进制部署，不接管集群调度与工作负载分发，不需要为它维护额外的控制面；并附带 [AI Infra 地图与 KubeOsprey](./ai-infra-atlas) 说明，把 Atlas 的 GPU、调度、训练、推理、存储、网络与观测/GitOps 七层对应到 KubeOsprey 的实际功能。

界面默认把 AI 运维放在台前：首屏是 AI SRE 运维总览，侧边栏第一组聚焦 AI SRE & Ops（算力监控、日志、告警、健康诊断、变更审批、PromQL），传统 K8s 资源管理组织在随后的底座分组中；原集群概览保留在 `/cluster-overview`。

- 相比 Headlamp、Kubernetes Dashboard 这类单集群工具，KubeOsprey 增加了共享的多集群工作空间、团队治理、可观测性和 AI 辅助工作流。
- 相比 Karmada 这类多集群编排控制面，KubeOsprey 不抢占写路径与调度权，也不内置 Karmada 视图或插件工程，只提供跨集群的统一观察与运维入口，两者可以配合使用。

如果你正在评估 KubeOsprey，请继续阅读[安装指南](./installation)。
