---
pageClass: arch-page
outline: [2, 3]
---

# 架构

KubeOsprey 以单个 Go 二进制交付，前端 React 应用直接内嵌其中。本页从系统总体架构开始，依次展开请求与身份、集群接入、资源运维、AI 与变更治理、通知与插件、监控与构建，覆盖每个功能域的组件、数据流和关键交互。

每张图都是可交互的 Archify 视图：默认播放数据流动效，支持滚轮缩放、拖动平移、双击节点钻取；图上方可以随时暂停动效、页内放大或新窗口打开。总体架构图里的组件带钻取入口，双击即可进入对应模块图。

<div class="arch-summary">
  <div><strong>17</strong><span>张交互图</span></div>
  <div><strong>19</strong><span>个总体组件</span></div>
  <div><strong>25</strong><span>条组件关系</span></div>
  <div><strong>4</strong><span>个引导视图</span></div>
</div>

<p class="arch-map__eyebrow">架构地图 · 6 个分组 / 17 张图</p>

<nav class="arch-map" aria-label="架构图索引">
  <div class="arch-map__card">
    <span class="arch-map__no">01 / SYSTEM</span>
    <a class="arch-map__title" href="#系统总体架构">系统全景</a>
    <p>组件边界、请求主路径与四个引导视图，先建立整体心智模型。</p>
    <div class="arch-map__links"><a href="#系统总体架构">总体架构</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">02 / REQUEST</span>
    <a class="arch-map__title" href="#资源-api-请求生命周期">请求与身份</a>
    <p>一次调用如何经过认证、缓存、RBAC 与静默刷新。</p>
    <div class="arch-map__links"><a href="#资源-api-请求生命周期">请求生命周期</a><a href="#认证、身份与权限判定">认证与权限</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">03 / CLUSTER</span>
    <a class="arch-map__title" href="#集群客户端同步生命周期">集群与资源</a>
    <p>直连与 Agent 隧道、资源同步、写路径、批量任务与历史。</p>
    <div class="arch-map__links"><a href="#集群客户端同步生命周期">集群同步</a><a href="#cluster-agent-注册与反向隧道">cluster-agent</a><a href="#资源同步、搜索与拓扑">资源同步</a><a href="#资源写路径、批量运维与历史">资源写路径</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">04 / OPERATE</span>
    <a class="arch-map__title" href="#日志中心、web-终端与代理">运维与交付</a>
    <p>日志、Web 终端、Helm 与健康诊断，覆盖高频运维动作。</p>
    <div class="arch-map__links"><a href="#日志中心、web-终端与代理">日志与终端</a><a href="#helm-管理与自动升级">Helm</a><a href="#集群健康诊断">健康诊断</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">05 / GOVERN</span>
    <a class="arch-map__title" href="#ai-会话与工具调用">AI 与治理</a>
    <p>工具调用的权限边界、MCP 接入，以及写操作的审批闸门。</p>
    <div class="arch-map__links"><a href="#ai-会话与工具调用">AI 工具调用</a><a href="#mcp-客户端接入">MCP</a><a href="#变更计划审批生命周期">变更计划</a></div>
  </div>
  <div class="arch-map__card">
    <span class="arch-map__no">06 / PLATFORM</span>
    <a class="arch-map__title" href="#告警采集与通知分发">平台与运行</a>
    <p>告警通知、插件运行时、监控指标与构建交付。</p>
    <div class="arch-map__links"><a href="#告警采集与通知分发">告警通知</a><a href="#插件安装与前端运行时">插件</a><a href="#监控指标数据流">监控指标</a><a href="#构建与交付流水线">构建流水线</a></div>
  </div>
</nav>

## Part I · 系统与请求 {#part-system}

先看全局结构，再跟一次请求穿过认证与 RBAC。

### 系统总体架构

浏览器加载内嵌的 React SPA；外部 MCP 客户端（Claude Code、Cursor 等）通过 `/api/v1/mcp` 接入。两者共用同一套 `/api/v1` 入口与认证。请求先经过 `RequireAuth` 与 RBAC 中间件，再分发到资源与运维、AI 助手、变更治理、可观测与缓存、插件运行时、任务调度、通知与审计。

所有集群访问统一由 `ClusterManager` 管理：它按集群维护 `ClientSet`，可以直连（in-cluster 或 kubeconfig），也可以通过[集群 Agent](./cluster-agent) 的反向隧道接入。指标查询路由到集群内的 Prometheus；informer 快照落库后，列表、全局搜索与拓扑查询直接读缓存；AI 与 MCP 的工具调用复用发起用户自己的 RBAC 权限，写操作进入变更计划等待审批。

<DiagramFrame src="/diagrams/zh/kube-osprey-architecture.html" title="KubeOsprey 系统总体架构" :height="540" />

图中的组件护照会列出可钻取的子图。当前总体图覆盖 19 个组件、25 条关系，并提供请求主路径、AI 与变更治理、多集群与可观测、平台与通知四个引导视图。

### 资源 API 请求生命周期

以 `GET /api/v1/pods?namespace=_all` 为例：请求使用 `auth_token` cookie 或 API Key 完成认证，通过带缓存的查询加载用户及其角色绑定，按资源动词完成校验后才进入处理器。读取优先走 Informer 缓存，未命中时回源 Kubernetes API。JWT 过期时，前端会静默调用 `POST /api/auth/refresh` 并重试原请求。

<DiagramFrame src="/diagrams/zh/kube-osprey-request-sequence.html" title="资源 API 请求生命周期" :height="520" />

JWT 本身有效期 24 小时，cookie 有效期 48 小时，两者之差就是静默刷新能够成功的窗口。API Key 格式与刷新行为详见[认证](/api/authentication)。

### 认证、身份与权限判定

`RequireAuth` 支持三种身份来源：JWT cookie、`Authorization: Bearer` API Key，以及集群 Agent 的注册凭据。认证只回答“是谁”，授权由 `pkg/rbac` 继续回答“能做什么”：角色绑定把用户、角色、资源动词和集群范围组合起来，`RBACMiddleware` 在进入处理器前完成判定。OIDC 登录、首次管理员初始化和 API Key 轮换都汇入同一套用户模型，避免出现旁路。

<DiagramFrame src="/diagrams/zh/kube-osprey-auth.html" title="认证、身份与权限判定" :height="540" />

关键边界：KubeOsprey 的角色模型独立于 Kubernetes RBAC；AI 与 MCP 不会使用服务账号越权，工具调用始终按发起用户当下的权限重新判定。

## Part II · 集群与资源 {#part-cluster}

从集群接入到资源读写，理解数据如何进入 KubeOsprey。

### 集群客户端同步生命周期

`ClusterManager` 每分钟对全部集群记录执行一次 reconcile，配置变更后调用 `TriggerClusterSync` 也会立即触发。对每个集群，它根据配置的凭据来源构建 `ClientSet`、选择接入模式，并在可用时自动发现 Prometheus 地址。构建失败属于可恢复状态，会在下一轮重试；删除或禁用集群后，对应客户端随之移除。

<DiagramFrame src="/diagrams/zh/kube-osprey-cluster-sync.html" title="集群客户端同步生命周期" :height="520" />

### cluster-agent 注册与反向隧道

对于服务端无法直接访问的集群，管理员以 Agent 模式添加集群，KubeOsprey 生成带权限档案（`readOnly`、`operator` 或 `custom`）的部署清单。Agent 就是同一个二进制以子命令方式运行。启动后它用 NaCl-box 加密凭据发起注册，服务端将注册 Token 与存储的哈希比对，校验通过后建立 `remotedialer` WebSocket 作为反向隧道，`ClientSet` 经由该隧道拨号访问集群 API。

<DiagramFrame src="/diagrams/zh/kube-osprey-cluster-agent.html" title="cluster-agent 注册与反向隧道" :height="540" />

部署步骤与权限档案说明见 [KubeOsprey Cluster Agent](./cluster-agent)。

### 资源同步、搜索与拓扑

`syncengine` 只对支持的资源 Kind 建立 reflector，默认关闭，按集群与资源类型逐步开启。列表、详情、全局搜索和拓扑优先读 `sync_objects` 快照；未覆盖的资源或按标签的实时查询回退到 Kubernetes API。Secret 内容不落快照，只保留元数据。拓扑把工作负载、服务、入口和存储关系拼成图，搜索结果则按资源类型与命名空间聚合。

<DiagramFrame src="/diagrams/zh/kube-osprey-resource-sync.html" title="资源同步、搜索与拓扑" :height="520" />

缓存不是强一致副本：同步延迟、未覆盖 Kind 和实时标签查询都会走回源路径。判断“页面为什么和集群不一致”时，先看该资源是否启用了同步。

### 资源写路径、批量运维与历史

写请求经过 RBAC 后进入资源处理器，按 `create`、`update`、`patch`、`delete` 动词分派，再通过 `ClusterManager` 的 `ClientSet` 落到目标集群。批量运维把多个目标拆成逐项任务，记录每项成功或失败；删除前抓取对象快照，写入资源历史，供后续对比和回滚参考。命名空间删除、节点封锁/驱逐等高风险操作有独立的确认与保护逻辑。

<DiagramFrame src="/diagrams/zh/kube-osprey-resource-write.html" title="资源写路径、批量运维与历史" :height="760" />

## Part III · 运维与交付 {#part-operate}

日志、终端、Helm 与健康诊断，覆盖高频运维动作。

### 日志中心、Web 终端与代理

日志中心按 Pod 与容器建立流式读取，支持关键字过滤、时间范围和下载；Web 终端通过 `exec` 子协议在浏览器与 kubelet 之间转发 stdin/stdout，并受 RBAC 的 `pods/exec` 权限约束。集群不可直连时，这两条链路都复用 `ClusterManager` 的 dialer，经 cluster-agent 隧道到达 API Server。

<DiagramFrame src="/diagrams/zh/kube-osprey-logs-terminal.html" title="日志中心、Web 终端与代理" :height="500" />

终端会话会写审计记录；日志流本身不落库，关闭页面即结束。生产环境建议结合操作审计一起排查“谁在什么时候执行了什么命令”。

### Helm 管理与自动升级

Helm 页面读取 release、版本历史与 values，支持安装、升级、回滚和卸载。自动升级由 `pkg/scheduler` 承担：调度器每分钟扫描启用的任务，用 10 分钟锁避免多副本重复执行；任务类型为 `helm_release_auto_upgrade`，只升不降，失败可按 release 历史回滚。release 历史同时写入 Kubernetes Secret 与 KubeOsprey 自己的历史表。

<DiagramFrame src="/diagrams/zh/kube-osprey-helm.html" title="Helm 管理与自动升级" :height="660" />

### 集群健康诊断

健康诊断用 `errgroup` 并行检查节点、Pod、PVC 和控制面，Prometheus Top 查询带 15 秒超时。每项检查有稳定的 check ID，前端负责本地化文案；`critical` 与 `warning` 按权重扣分，最终给出集群健康分和可展开的异常项。诊断只读，不修改集群状态。

<DiagramFrame src="/diagrams/zh/kube-osprey-health.html" title="集群健康诊断" :height="560" />

## Part IV · AI 与治理 {#part-govern}

AI 与 MCP 的权限边界，以及所有写操作的审批闸门。

### AI 会话与工具调用

[AI 助手](./ai-assistant)通过 `POST /api/v1/ai/chat` 建立 SSE 流，并针对配置的 LLM 提供方运行 Agent 循环。模型提出的每次工具调用都要经过 `AuthorizeToolForUser`，它把调用映射到发起用户自身的 RBAC 权限，因此助手的能力永远不会超过使用它的人。只读工具直接执行并脱敏结果；写工具不再直接落地，而是转成变更计划，由人工在变更中心审批后执行。

<DiagramFrame src="/diagrams/zh/kube-osprey-ai-toolcall.html" title="AI 助手与变更治理" :height="540" />

### MCP 客户端接入

MCP 端点默认关闭，开启后外部客户端通过 `/api/v1/mcp` 使用 Streamable HTTP 接入，沿用 KubeOsprey 登录态，并按用户做滑动窗口限流（默认 60 次/分）。工具面分两类：只读工具覆盖资源、工作负载、事件、日志、节点/Pod 指标和 Prometheus 查询；计划工具覆盖创建、追加、完成、查询与执行变更计划。MCP 没有直接写工具，`apply_change_plan` 必须携带创建计划时返回的一次性 `approval_token`。

<DiagramFrame src="/diagrams/zh/kube-osprey-mcp.html" title="MCP 客户端接入与工具调用" :height="500" />

### 变更计划审批生命周期

变更计划把“想做什么”和“是否允许执行”拆开。计划从 `CREATED` 进入 `PENDING`，等待具备审批权限的人处理；创建者不能审批自己的计划。批准后进入 `APPLYING`，按步骤顺序执行，每步保存 before 快照；全部成功为 `APPLIED`，失败为 `FAILED`，其余步骤标记 `SKIPPED`。`PENDING` 默认 30 分钟过期；回滚按快照逆序执行，状态为 `ROLLING_BACK` → `ROLLED_BACK` 或 `ROLLBACK_FAILED`。执行使用一次性 token，并在事务里与状态 CAS 一起消费，避免重复执行。

<DiagramFrame src="/diagrams/zh/kube-osprey-changeplan.html" title="变更计划审批生命周期" :height="520" />

状态机、审批权限和回滚语义的细节见[变更计划](./change-plans)。

## Part V · 平台与运行 {#part-platform}

通知、插件、指标与构建，构成平台的外围运行面。

### 告警采集与通知分发

`notifypoller` 每分钟轮询一次告警源，首次轮询只做预热，避免把存量告警全部发出；事件窗口为 5 分钟，指纹 TTL 为 24 小时，同一指纹在窗口内只通知一次。没有订阅者的告警直接跳过。通知渠道支持钉钉、企业微信、飞书、Slack 和通用 Webhook，投递结果写回 channel 状态，失败可按策略重试。

<DiagramFrame src="/diagrams/zh/kube-osprey-notification.html" title="告警采集与通知分发" :height="760" />

配置与渠道模板见[告警中心](./alert-center)。

### 插件安装与前端运行时

插件支持三种来源：`tar.gz` 上传、Catalog 和 npm。服务端限制包体 50 MiB、解压后 200 MiB、最多 10000 个条目，manifest 不超过 1 MiB，并要求 SDK `>=0.0.6`。安装后前端通过 Module Federation 加载插件，host 名固定为 `kite`；插件可以注册页面、导航项和设置面板，后端按 manifest 声明挂载 API 与权限。

<DiagramFrame src="/diagrams/zh/kube-osprey-plugins.html" title="插件安装与前端运行时" :height="560" />

插件开发与 manifest 字段见[插件系统](/plugins/)。

### 监控指标数据流

[监控](./monitoring)页面的指标来自集群内的 Prometheus，由 KubeOsprey 自动发现或按 [Prometheus 设置](/config/prometheus-setup)指定。查询按集群分别路由：集群内地址经 Kubernetes API proxy 转发，Agent 模式集群走隧道拨号，其余直连。`pkg/prometheus` 发出 `Query` 与 `QueryRange` 请求，`pkg/metrics` 在 `/api/v1/prometheus/*` 下暴露端点并做 RBAC 过滤；Prometheus 不可用时，Pod 实时指标回退到 `metrics-server`。

<DiagramFrame src="/diagrams/zh/kube-osprey-metrics-dataflow.html" title="监控指标数据流" :height="470" />

### 构建与交付流水线

`make build` 先在 `ui/` 中执行 `pnpm build`，Vite 产物输出到 `static/`；`static.go` 用 `//go:embed` 嵌入该目录，`go build` 以 `CGO_ENABLED=0`、`-trimpath` 编译出 `kube-osprey` 二进制，版本信息通过 `ldflags` 注入。同一个二进制打包为容器镜像，并由 Helm chart 部署。`make dev` 会编译后端、以 `-v=5` 在后台运行，再启动 Vite 开发服务器，由它代理 `/api` 并提供热更新。

<DiagramFrame src="/diagrams/zh/kube-osprey-build-pipeline.html" title="构建与交付流水线" :height="460" />

Helm 安装路径见[开始](./installation)。

### 图示与源码索引 {#图索引}

<div class="arch-source-table">

| 图 | 关注点 | 主要源码入口 |
| --- | --- | --- |
| 系统总体架构 | 组件边界、请求主路径、AI 与治理、平台扩展 | `routes.go`、`pkg/cluster`、`pkg/ai` |
| 资源 API 请求生命周期 | 认证、RBAC、缓存读取、回源 | `routes.go`、`pkg/rbac`、`pkg/syncengine` |
| 认证、身份与权限判定 | JWT / API Key / Agent 凭据、角色绑定 | `pkg/auth`、`pkg/rbac` |
| 集群客户端同步生命周期 | 每分钟 reconcile、接入模式、Prometheus 发现 | `pkg/cluster` |
| cluster-agent 注册与反向隧道 | 注册、NaCl-box、remotedialer | `pkg/cluster/agent`、`cmd` |
| 资源同步、搜索与拓扑 | reflector、`sync_objects`、回源、拓扑 | `pkg/syncengine` |
| 资源写路径、批量运维与历史 | 写动词、批量任务、快照与历史 | `pkg/resources`、`pkg/history` |
| 日志中心、Web 终端与代理 | 日志流、exec、隧道拨号 | `pkg/logs`、`pkg/terminal` |
| Helm 管理与自动升级 | release 操作、调度锁、升级/回滚 | `pkg/helm`、`pkg/scheduler` |
| 集群健康诊断 | 并行检查、评分、Prometheus Top | `pkg/health` |
| AI 助手与变更治理 | Agent 循环、工具授权、计划闸门 | `pkg/ai`、`pkg/changeplan` |
| MCP 客户端接入 | 接入、限流、工具面、一次性 token | `pkg/mcpserver`、`routes.go` |
| 变更计划审批生命周期 | 状态机、审批、执行、回滚 | `pkg/changeplan` |
| 告警采集与通知分发 | 轮询、指纹、渠道投递 | `pkg/notify` |
| 插件安装与前端运行时 | 三种来源、包限制、Module Federation | `pkg/plugins`、`ui/src/plugins` |
| 监控指标数据流 | Prometheus 路由、查询、回退 | `pkg/prometheus`、`pkg/metrics` |
| 构建与交付流水线 | 前端构建、embed、镜像与 Helm | `Makefile`、`static.go`、`Dockerfile` |

每张图都由 [`docs/diagrams/`](https://github.com/fadewalk/kube-osprey/tree/main/docs/diagrams) 中的规格文件经 [Archify](https://github.com/tt-a1i/archify) 生成。代码结构变化后，修改对应规格并重新生成 HTML 即可；该目录下的 README 列出了具体命令与质量门。

</div>
