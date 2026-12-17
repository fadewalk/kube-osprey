# AI Infra 地图与 KubeOsprey

[AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) 是一张从 GPU 到 Token 的云原生 AI 基础设施地图，按 **7 层、69 个组件**梳理算力、调度、训练、推理、数据、网络与平台观测/GitOps。

这张地图放在文档里，用来回答“一套 AI Infra 应该由哪些组件组成、每一层为什么重要”。KubeOsprey 产品本身只保留日常真正会用到的运维功能；本页说明 **Atlas 的七层和 KubeOsprey 现有功能如何对应，以及 KubeOsprey 怎样把这些层串成一条可操作的工作流**。

![AI Infra Atlas 首页](/screenshots/ai-infra-atlas.png)

[打开 AI Infra Atlas 交互地图 ↗](https://fadewalk.github.io/ai-infra-atlas/)

## 地图与工作台的分工

| | 负责回答 | 边界 |
| --- | --- | --- |
| **AI Infra Atlas（文档地图）** | 应该有哪些组件、每一层怎么选型、组件之间怎么协作 | 知识地图与学习入口，不连接集群、不改集群 |
| **KubeOsprey（运维工作台）** | 这些组件在集群里跑得怎么样、哪里卡住、怎么定位和变更 | 轻量单二进制工作台，不安装组件、不接管调度与控制面 |

KubeOsprey 不会重复实现 GPU Operator、HAMi、Kueue、Volcano、vLLM、Argo CD 这些组件；它做的是把这些组件产生的资源、状态、事件、指标和日志放进同一个视图，用统一的资源关系把它们串起来。

## 七层地图与 KubeOsprey 功能对应

| Atlas 层 | 这一层解决什么 | KubeOsprey 对应能力 | 相关文档 |
| --- | --- | --- | --- |
| **L1 算力与设备** | GPU 如何被发现、切分、分配 | [算力资源](./gpu)页展示节点与卡级归属、精确/推断标记、NVSentinel 等组件写入的健康条件与节点 Taint；[健康诊断](./health-diagnostics)检查 NotReady 与节点压力；[监控](./monitoring)接 Prometheus/DCGM 看利用率趋势 | [GPU 与加速卡](./gpu) · [监控](./monitoring) |
| **L2 队列与调度** | 作业如何排队、成组、抢占 | 算力资源页的排队归因与队列视图会读取 Kueue 的 ClusterQueue/Workload 与 Volcano 的 PodGroup，保留调度器失败原文；Pod 事件与工作负载状态用于确认是否卡在配额或 gang 调度 | [GPU 与加速卡](./gpu) |
| **L3 训练编排** | 把 N 个 Pod 变成可恢复作业 | 算力资源页沿 ownerReferences 把卡归属到 Job、JobSet、PyTorchJob、TFJob、RayCluster、RayJob 等上层对象；[批处理任务](./batch-operations)与工作负载页查看对象状态；[日志中心](./log-center)聚合多 Pod 日志，[AI 助手](./ai-assistant)辅助排障 | [GPU 与加速卡](./gpu) · [日志中心](./log-center) · [AI 助手](./ai-assistant) |
| **L4 推理服务** | 把权重变成可服务的在线服务 | 工作负载、服务与路由、Gateway API 资源统一查看；[Kube Proxy](./kube-proxy)直接访问 Pod/Service；[监控](./monitoring)、日志、事件定位服务异常；推理工作负载同样支持上层对象归属追踪（如 InferenceService） | [Kube Proxy](./kube-proxy) · [监控](./monitoring) · [日志](./logs) |
| **L5 数据与存储** | 原料从哪里来、模型和 checkpoint 放哪里 | 存储卷声明、持久卷、存储类资源视图；[健康诊断](./health-diagnostics)的 storage 检查项覆盖 PVC 绑定与容量问题；事件与[资源历史](./resource-history)用于追查变更 | [健康诊断](./health-diagnostics) · [资源历史](./resource-history) |
| **L6 高速网络** | 数据面如何把卡、节点与存储连起来 | 节点、Pod、Service、Ingress、NetworkPolicy 与 Gateway API 的统一资源视图，[相关资源](./related-resources)和拓扑视图串联依赖，日志/事件辅助定位；不替代 CNI、SR-IOV、RDMA 专项诊断工具 | [相关资源](./related-resources) · [日志中心](./log-center) |
| **L7 平台与观测 + GitOps** | 监控、发布、多集群与治理 | [监控](./monitoring)与 PromQL 查询、[告警中心](./alert-center)、[日志中心](./log-center)、[健康诊断](./health-diagnostics)、[AI 助手](./ai-assistant)；[变更计划](./change-plans)与[资源历史](./resource-history)提供审批、回滚与审计；[Karmada 只读视图](./karmada)和多集群总览统一观察跨集群分发 | [监控](./monitoring) · [告警中心](./alert-center) · [Karmada 只读视图](./karmada) |

## KubeOsprey 是怎么把地图串起来的

地图是分层的，但值班时遇到的问题往往跨层。KubeOsprey 用四段链路把这些层接到一起：

### 1. 一个入口看所有集群

- 多集群总览给出每个集群的 Ready 健康条件、节点/Pod 规模和跨集群工作负载分布，故障集群排在前面。
- 全局搜索支持跨集群查找资源，先把“问题在哪一层、哪个集群”定位出来。
- 集群级 RBAC 让同一套界面按权限展示不同集群，不要求每个团队直连 kubeconfig。

### 2. 沿资源关系跨层定位

KubeOsprey 不只是把资源按 Kind 平铺，而是尽量沿着真实关系往上、往下走：

- **算力 → 作业**：Pod → ReplicaSet / Job / JobSet / PyTorchJob / TFJob / RayCluster / RayJob / InferenceService，直接把一张卡归到具体训练或推理任务。
- **调度 → 队列**：Pending Pod → Kueue Workload / ClusterQueue 或 Volcano PodGroup，区分“卡不够、配额没批、成组没凑齐”。
- **工作负载 → 依赖**：Pod → Service / Ingress / Gateway API → PVC / PV，配合相关资源视图与拓扑视图查看上下游。
- **节点 → 故障信号**：Node 资源、Condition、Taint 与设备插件上报的 GPU 资源结合，解释节点为什么不可调度或被隔离。

### 3. 在同一上下文完成排障

- 指标（Prometheus / DCGM）、告警（Alertmanager）、事件、日志（单 Pod 与多 Pod 日志中心）挂在同一套集群上下文里，不需要在多个工具间复制资源名。
- 健康诊断把节点、工作负载、存储、平台组件风险汇总成评分与可操作列表。
- 内置 AI 助手可以读取当前资源、日志和指标，遵循当前用户 RBAC；MCP 客户端也可以接入同一套能力。

### 4. 变更与治理闭环

- 在线编辑 YAML、扩缩容、重启、批量改镜像、Web 终端、kubectl、Kube Proxy 访问，覆盖日常运维动作。
- 敏感变更走**变更计划**：AI 或 CI 发起的写操作先挂起，人工批准后执行，并支持回滚。
- **资源历史**记录资源版本变化，RBAC 与审计日志记录谁在什么时间改了什么。
- **Karmada 只读视图**展示成员集群、资源分发与 Work 状态；GitOps 控制器（Argo CD、Flux）继续负责发布，KubeOsprey 负责观察结果、审批变更和追踪历史。

## 边界：不做什么

- **地图不放进产品菜单**：产品界面只放实际可用功能，地图与选型知识留在文档。
- **不安装组件**：不在 KubeOsprey 里部署 GPU Operator、HAMi、Kueue、Volcano、vLLM、Argo CD 等。
- **不接管调度与控制面**：不替代 Kubernetes 调度器、Kueue、Volcano、Karmada 或 GitOps 控制器。
- **不做专项硬件诊断**：MIG 切分、vGPU 管理、RDMA 抓包、GPU reset 等继续交给对应组件与工具；KubeOsprey 把它们的资源与状态汇总到统一视图。

## 在产品里找到文档

KubeOsprey 产品的登录页页脚、初始化页，以及登录后的头像菜单里都有「产品文档」链接，点击会跳转到本站。文档导航中的 **AI Infra 地图** 就是本页；需要查看交互式生态地图时，再打开 [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/)。