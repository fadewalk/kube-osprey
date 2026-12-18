# 让 Claude Code / Cursor 安全操作生产 K8s：MCP 只读沙箱 + ChangePlan 审批与影响面评估实战

把 Claude Code、Cursor 这类编码 Agent 接到生产 Kubernetes 上，最大的风险从来不是「它能干什么」，而是「它一句话就能干什么」。KubeOsprey 的 Agentic Ops 网关用三层安全闸门回答这个问题：**身份闸门（RBAC）→ 只读沙箱（MCP 工具面）→ 审批闸门（ChangePlan 状态机）**。本文基于真实实现——[`pkg/mcpserver/tools.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/mcpserver/tools.go)、[`pkg/ai/tool_authorization.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/ai/tool_authorization.go)、[`pkg/changeplan/service.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/changeplan/service.go)、[`pkg/changeplan/blast_radius.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/changeplan/blast_radius.go)——拆解每一层。

## 接入形态

MCP 端点是 `pkg/mcpserver/server.go` 暴露的 Streamable HTTP 端点 `/api/v1/mcp`，Claude Code / Cursor 按 [MCP 服务器](./mcp-server) 文档配置即可。要点：

- **身份沿用现有登录态**（会话或 API Key），进入 handler 前由统一鉴权中间件解析为 `model.User`——Agent 没有独立的超级身份。
- **开关与限速是运行时设置**：`MCPEnabled` 由 DB 驱动（bootstrap 默认关闭），每用户每分钟工具调用预算默认 60 次（`auth.go` 的滑动窗口 `rateLimiter`，可在设置中调整），被限流的调用直接拒绝。

## 第一层：工具面本身就是只读沙箱

`pkg/mcpserver/tools.go` 注册的工具分六组：核心资源（`list_clusters`/`list_namespaces`/`list_resources`/`get_resource`）、工作负载（`list_workloads`/`get_workload`/`get_workload_history`）、Pod（`get_pod`/`get_pod_logs`，日志尾部硬顶 1000 行）、访问性（`list_events`/`list_endpoints`/`check_permission`）、指标（`get_node_metrics`/`get_pod_metrics`/`prometheus_query`/`prometheus_query_range`）与 GPU（`get_gpu_overview`/`list_gpu_nodes`/`get_gpu_queue`/`get_gpu_diagnosis`/`get_gpu_finops`）。

两个结构性保证：

1. **MCP 面上没有任何直接写工具**。`dangerLevelReadOnly = "LOW"`；写操作只有一条路——下面的 ChangePlan。每个工具的 MCP annotations 都带 `ReadOnlyHint`，结果包在 `{dangerLevel, data}` 信封里返回，客户端可以据此做 UI 分级。
2. **每次调用先过 RBAC**。`dispatchTool` 的顺序是：解析用户 → 解析目标集群 → `permissions()` 声明所需权限 → `authorizeToolCall` 逐条用 `rbac.CanAccess` 校验（第一条不满足即拒绝）→ 执行 → `recordAudit` 落 `MCPAuditLog`（用户、工具、集群、参数摘要截断 512 字符、耗时、成败与错误）。失败同样落审计。

权限声明是按工具逐参数推导的。例如 `get_pod_logs` 要求该 Namespace 的 `pods/log` 动词（`pkg/ai/tool_authorization.go` 的 `requiredToolPermissions`）；`query_prometheus` 要求全命名空间 pods 读；GPU 五件套只做集群级门控（`ClusterOnly`），但诊断报告内部的日志指纹会在 `pkg/gpu` 里**再按 Namespace 逐个校验** `pods/log`——无权限的 Pod 日志根本不会被拉取（见[因果诊断深挖](./causal-diagnosis-eval)）。

关键机制是 `pkg/ai/tool_authorization.go` 的 `RunTool`：它是 MCP 工具的统一执行入口，先查 `readOnlyTools` 白名单（11 个只读工具），不在白名单内的工具在这个面上**不存在**——`"tool %q is not available on this surface"`。同一套 `AuthorizeToolForUser` 也服务聊天助手，两条入口共享同一份权限语义，不会出现「聊天拦住了、MCP 漏了」的分叉。

## 第二层：写操作只能以 ChangePlan 形态存在

`planMutationTools` 定义了六个可审批的写工具：`create_resource`、`apply_resource`、`update_resource`、`patch_resource`、`delete_resource`、`helm_upgrade_release`。它们在 MCP 面上不能直接执行，只能作为变更计划的步骤。聊天侧同理：`ExecuteTool` 检测到写工具且计划模式开启时，自动改道 `SubmitMutation`（`pkg/changeplan/chat_router.go`）生成待审批计划，而不是直接执行。

MCP 面上的计划工具族（`pkg/mcpserver/plan_tools.go`）：`create_change_plan` → `append_change_plan_step` → `finalize_change_plan` → `get_change_plan_status` → `apply_change_plan`。Agent 负责编排与观察，人类负责批准。

## 第三层：ChangePlan 状态机与一次性 token

`pkg/changeplan/service.go` 实现的状态机：

```
CREATED → PENDING → APPROVED → APPLYING → APPLIED / FAILED
                ↘ REJECTED            ↘ (token 已消费，重放即失败)
        (TTL 到期 → EXPIRED)
```

安全性质逐条对应实现：

- **创建者不能自批**：`ApprovePlan`/`RejectPlan` 检查 `plan.UserID == approver.ID` 即拒绝。
- **一次性审批 token**：`CreatePlan` 生成 32 字节 crypto/rand 的十六进制 token，以 `SecretString` 加密存储，**只在创建响应里返回一次**。`ApplyPlan` 用 `subtle.ConstantTimeCompare` 比对，并在同一条 UPDATE 里完成 `APPROVED → APPLYING` 的 CAS 并清空 token——重放与并发双应用都会因 `RowsAffected == 0` 失败。
- **服务端 dry-run**：`AppendStep` 对每一步做 `ai.DryRunMutation`，把变更前/后的对象快照存进步骤（`BeforeJSON`/`AfterJSON`），审批者在 UI 里看到的是真实差异而不是描述文字。
- **RBAC 双检**：追加步骤时对创建者校验一次；`ApplyPlan` 执行时经 `ai.ExecuteMutation` **再校验一次**——审批期间权限被收回的计划无法执行。
- **顺序执行、首败即停**：某步失败后其余步骤标记 `skipped after earlier failure`，计划整体落 `FAILED` 并通知。
- **TTL 过期**：每次查询与操作前 `expireStalePlans` 把超时 PENDING 计划翻成 `EXPIRED`。
- **全程通知与审计**：PENDING / APPLIED / FAILED 事件经 `pkg/notify` 推送到已配置的渠道（钉钉/飞书/Slack/webhook），状态迁移写 klog 与审计。

## 影响面评估：审批者先看爆炸半径

`pkg/changeplan/blast_radius.go` 在**每次** `AppendStep` 时计算步骤级 `StepImpact` 并聚合计划级 `BlastRadius`：

- 目标提取：从工具参数（kind/name/namespace/nodeName/yaml，Helm release 单独识别）解析出受影响对象。
- 只读探测（5 秒超时、尽力而为、失败不阻断）：工作负载的副本数、selector 匹配到的**存活 Pod 数**与 GPU 申请量（`nvidia.com/gpu`/`amd.com/gpu`）；节点操作统计该节点上全部存活 Pod。
- 风险分级 `stepRisk`：节点级操作与删除集群关键资源（Namespace/Node/PV/CRD/Webhook 配置等 `coreKinds`）= **critical**；删除工作负载、修改关键资源 = high；Helm 升级波及 GPU = high；`create_resource` = low。
- 聚合规则：风险取各步最大值；**破坏性步骤横跨 ≥2 个 Namespace 时风险再升一级**并写明原因；计划的 `DangerLevel` 只升不降。

审批中心因此呈现的是「这次变更会动 2 个命名空间的 3 个工作负载、涉及 8 张 GPU、含删除操作」这样的量化影响，而不是一行描述。

## 端到端时序

以「重启一个僵死的训练 rank」为例：

1. Agent（Claude Code）调 `get_gpu_diagnosis`（只读，过 RBAC，落审计）拿到 `nccl_collective_stall` finding 与 `SuggestedPlan`；
2. `create_change_plan` 建计划，拿到一次性 token；`append_change_plan_step` 提交 `delete_resource` 步骤——服务端 dry-run + 影响面计算随之发生；
3. `finalize_change_plan` 进入 PENDING，通知渠道收到摘要；人类在 UI 审批（创建者本人被拒绝）；
4. Agent 轮询 `get_change_plan_status` 见 APPROVED 后 `apply_change_plan(plan_id, token)`：token 常时比对 + CAS 消费 → 逐步执行（RBAC 复检）→ APPLIED；
5. 任何重放（再用同 token）与第二次应用都失败；全程 MCP 审计日志 + 计划状态可回溯。

## 小结

这套设计的取舍很明确：牺牲「Agent 直接改集群」的爽快，换取**可审计、可拒止、可回溯**的生产级 Agent 运维。只读沙箱让 Agent 的日常价值（看状态、查日志、跑诊断）零风险兑现；写操作的全部能量被收进一个带 dry-run、影响面与一次性 token 的审批漏斗。对接入方来说，需要的只是 MCP 客户端配置与一套已有的 RBAC 角色。

延伸阅读：[MCP 服务器](./mcp-server)、[变更计划](./change-plans)、[GPU FinOps 深挖](./gpu-finops-case)。
