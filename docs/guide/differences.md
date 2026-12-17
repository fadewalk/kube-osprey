# 与 Kite 的区别

KubeOsprey 从 [Kite](https://github.com/kite-org/kite) 分叉而来，现在已经独立发展。这一页说明两边到底差在哪，方便你判断该用哪个、也方便从上游迁移过来的人找到对应功能。

## 一句话概括

Kite 是通用、克制的 Kubernetes 控制台；KubeOsprey 在这个底座上加了**一整套面向运维团队的治理能力**——变更审批、权限矩阵、审计、节点分池、本地授权、资源同步引擎——并把品牌、部署、文档全部独立出来。

## 品牌与工程

| 项目 | Kite | KubeOsprey |
| --- | --- | --- |
| 项目名 / 二进制 | Kite | KubeOsprey |
| Go module | `github.com/kite-org/kite` | `github.com/fadewalk/kube-osprey` |
| 环境变量前缀 | `KITE_*` | `KUBE_OSPREY_*` |
| 发布渠道 | Docker Hub / 上游 chart 仓库 | GHCR（镜像 + OCI chart）+ GitHub Releases 二进制 |
| 版本检查 | 指向上游 | 指向本仓库 |
| 埋点 | 有 | 已移除 |

改名是全量的：镜像、chart 名、资源名前缀、UI 文案、npm 插件通道说明都跟着变。从 Kite 迁移时，`KITE_*` 环境变量需要改成 `KUBE_OSPREY_*`。历史遗留的 `kite-favorites` 本地存储迁移、`kite.io/debug-container` 注解回退也已移除，前端只认新前缀。

## 权限与账号

上游只有基础的 RBAC 映射，KubeOsprey 补了一整套：

- **本地用户组**，成员可以带过期时间，到期自动失效
- **角色分配过期**，临时授权不用手动回收
- **权限矩阵编辑器**，按资源 × 动词勾选，比手写 YAML 直观
- **用户有效权限视图**，能查清「这个人到底能干什么」
- **强制改密**：新建用户、管理员重置密码后，首次登录必须改
- **密码策略**：有效期、复杂度、历史复用检查
- **签名密钥轮换**：`/api/v1/admin/auth-token/rotate`，轮换后旧 token 失效
- **本地授权**：离线 license，支持 `community` / `active` / `expiring` / `expired` 四种状态

审计方面补了 HTTP 操作审计、请求 ID 串联、保留期配置和按模块跳过。

## 界面与信息架构

KubeOsprey 把 AI 运维放在台前，K8s 底座退居二线：

- **默认首屏是 AI SRE 运维总览**：GPU 算力健康、AI 助手排查入口、变更审批待办与常用运维跳转集中一屏；原集群概览保留在 `/cluster-overview`
- **侧边栏第一组聚焦 AI SRE & Ops**：算力监控、多集群算力、日志中心、告警中心、健康诊断、变更审批、PromQL；传统 K8s 资源分组（工作负载、网络、存储、配置、安全、集群平台）依次排在后面的底座分组中
- **没有 Karmada 只读视图，也没有内置插件工程**：跨集群编排与分发继续交给 Karmada、GitOps 等外部控制面，KubeOsprey 只做观察与审批；GPU 页面是内置页面，仓库不再随附插件包

## 集群管理

- **节点分池**：给节点打 `kite.io/node-pool` 标签分组，工作负载可以按池调度
- **Cluster Agent 权限档位**：`read-only` / `operator` / `admin` / `custom`，内网集群也能精细控权
- **Agent Token 生命周期**：轮换、吊销接口齐全，被吊销的会话立即断开
- **多集群汇总页**：所有集群的节点、Pod、健康分放一屏，带 Ready 健康条件（原因、已持续时长，故障集群优先）
- **跨集群搜索与工作负载分布**：跨集群搜索带来源集群标签；同名 Deployment / StatefulSet / DaemonSet 的副本就绪情况按集群并排
- **健康诊断**：跑一组检查项，给出 0–100 的分数和问题清单
- **kubeconfig 导入向导**：两步导入，先解析预览再落库

## 工作负载与运维

- **批量操作**：批量扩缩容、批量换镜像、批量重启，全部走变更单
- **镜像版本管理器**：按镜像维度看哪些工作负载在用、能升到哪个版本
- **变更单审批工作台**：批量审核、冲突警告，危险操作不再靠口头确认
- **CI Webhook 触发 Helm 升级**：可以要求先过变更单审批
- **Pod 条件时间线**：把 Ready / Scheduled / Initialized 的变化画在时间轴上
- **终端增强**：剪贴板菜单、快捷键、断线自动重连，以及可配置的 break-glass 开关
- **Pod 文件浏览**：进入容器看目录、下载文件（有路径校验）
- **导出**：YAML 单对象导出、列表 CSV 导出

## 可观测

- **资源同步引擎**：把常用资源镜像进数据库，列表页不再每次都打 API Server
- **拓扑图**：除了 owner 关系，还画 selector、ConfigMap/Secret 引用、存储挂载
- **PromQL Explorer**：网页里直接写查询、看图表
- **监控扩展**：PVC 用量、节点与 Pod 的扩展图表、自定义时间范围
- **告警中心**：接 AlertManager，支持创建和删除 silence
- **日志中心**：跨 Pod 聚合查询
- **通知渠道**：变更单生命周期事件、集群告警和 Warning 事件都能推到外部渠道
- **GPU 与加速卡**：卡级归属（UUID 精确 / 数量推断两级）、直接读 NVSentinel 写的健康条件、排队归因；上游没有这个模块，社区提案最终以"建议做成插件"关闭

## AI 能力

两边的实现是**两套**，不兼容：

- Kite 走 `pkg/ai/mcp_server.go`，用 API key 认证
- KubeOsprey 走自研的 `pkg/mcpserver`，用登录用户上下文认证，工具调用会落到权限检查上
- KubeOsprey 的 AI 变更默认走**变更单审批**，AI 不能直接改生产
- 待确认动作的会话保留 24 小时

## 性能

- informer 缓存剥离 CRD 的 `openAPIV3Schema` 和 Secret 载荷，详情页直连 API Server 取全量
- 常用资源预热 LIST，首屏不再并发打一堆 LIST
- QPS / Burst、缓存同步超时都可以按集群调

## 安全加固

分几个批次做的：

| 加固项 | 做法 |
| --- | --- |
| 镜像标签查询 SSRF | 私有仓库白名单，非白名单地址直接拒绝 |
| WebSocket 劫持 | 同源校验，loopback 例外 |
| 代理响应注入 | 剥离 origin-wide 响应头，响应沙箱化 |
| 用户模拟 | 转发前剥离调用方自带的 `Impersonate-*` 头，防止提权 |
| 启动密钥 | 默认密钥或长度不足 32 字符直接拒绝启动 |
| API Key 比较 | 常量时间比较，防时序侧信道 |
| 登录错误 | 不再把 provider 内部错误回显给客户端 |
| 审计查询 | 分页上限 100，防止一次拉全表 |

## 上游还在持续吸收

这不是一次性分叉就断掉的关系。上游的安全修复和功能改进会按批次 cherry-pick 进来，比如 TLS 支持、SSRF 防护、WebSocket 同源校验、CRD 缓存剥离、监控图表扩展，都已经合并进本仓库。

吸收原则：**安全和正确性优先，UI 与 AI 相关视结构差异决定是移植还是重写**。

## 已知遗留

节点池标签仍沿用上游的 `kite.io/node-pool`，没有改成新前缀——改了会让已经打标的节点失效。如果你要迁移，按这个 key 处理。

## 该用哪个

- 想要一个轻量、跟随上游节奏的 K8s 控制台：用 Kite
- 需要审批流、细粒度权限、审计、内网集群纳管、离线授权：用 KubeOsprey
- 已经用 Kite 又想迁过来：环境变量改名、kubeconfig 重新导入，其余数据模型变化不大