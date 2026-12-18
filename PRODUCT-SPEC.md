# KubeOsprey 产品与技术规格（Product & Architecture Spec）

> 本文是 KubeOsprey 的长期产品路线与架构规范，是产品方向与架构红线的唯一事实源（source of truth）。
> 所有 AI 编程代理与开发者在开始新功能前必须先遵循本文；工程协作细则与红线摘要见 [AGENTS.md](./AGENTS.md)。
> 规范状态：已拍板（2026-12）。修订本文需产品负责人确认。

## 1. 战略定位与目标用户

### 1.1 一句话定位

KubeOsprey 是一个**轻量、单二进制的 AI 原生运维工作台（AI-Native SRE & Lightweight GPU Ops Workspace）**：以标准 Kubernetes 控制台为底座，向上构建三大核心能力——GPU 算力洞察与 FinOps、训练/推理全栈因果诊断（AI SRE）、安全 AI 运维网关（Agentic Ops）。

标准 K8s 控制台**只是基座，不是终点**；系统的差异化价值全部来自三大支柱（见第 2 节）。

### 1.2 目标用户

| 用户画像 | 典型场景 | 核心诉求 |
| --- | --- | --- |
| 中小 AI 团队（数人到数十人、几张到几百张卡） | 训练任务排队、卡被占满却不知道谁占的、任务 hang 住无从下手 | 不折腾重型底座即可秒级接入；快速回答"卡在哪、谁在用、为什么慢" |
| 传统企业 AI 部门 | GPU 资产散落在多个集群与团队，成本无法分摊、利用率说不清 | 卡级归属与成本分摊、审批合规、审计留痕 |
| 平台工程团队（Platform Engineering） | 为内部多条 AI 业务线提供统一算力入口与运维门禁 | RBAC/审批/审计内建，AI Agent 可控接入，开放 API/MCP |

### 1.3 产品边界一句话

不做重型联邦与调度控制面，不做侵入式 Agent；**单二进制 + 只读观测 + 审批式变更**，是全部能力的统一交付形态。

## 2. 核心三大产品支柱

### 2.1 支柱一：GPU 算力省钱与 FinOps（GPU Insight & FinOps）

- **无侵入卡级归属**：通过 Kubernetes API（Discovery/Dynamic Client）读取工作负载 spec、device-plugin/调度器扩展资源、node GPU 拓扑，推断"哪张卡被哪个 Namespace/工作负载/团队/任务占用"；不在用户集群注入任何采集组件。
- **闲置与低效占卡识别**：结合 Prometheus/DCGM 指标（GPU 利用率、显存占用、Xid 事件等）识别整卡闲置、显存驻留但算力空闲、长周期低利用率等浪费模式，输出可行动的回收/迁移建议。
- **成本分摊（Cost Allocation）**：按集群/命名空间/团队/任务维度归集 GPU·CPU·内存成本，支持按实际利用率折算分摊。
- **优雅降级（Graceful Degradation）**：Prometheus 或 DCGM Exporter 缺失时自动降级为"只报归属、不报利用率"，UI 明示数据源缺失，不阻断其余能力。

### 2.2 支柱二：训练与推理全栈因果诊断（AI SRE / Causal Diagnostics）

- **数据源连接器**：K8s Events、Pod 日志指纹、DCGM/指标序列、调度器队列（pending/抢占/gang 调度状态）。
- **诊断知识库**（持续扩展）：
  - **NVIDIA Xid 错误分级**：常见 Xid 错误码的语义、严重度分级与建议动作；
  - **NCCL Slow-Rank / 卡死**：straggler 定位、通信超时链路归因；
  - **vLLM / SGLang 推理健康与 OOM**：prefill/decode 延迟、KV cache 压力、显存碎片化排查；
  - 调度排队、抢占与 gang 调度失败归因。
- **输出形态**：结构化诊断报告（证据链 + 根因假设 + 置信度），并可一键生成**可审批的修复变更单（ChangePlan）**。
- 所有诊断规则与 Agent 行为必须进入离线评测集（见第 5 节）。

### 2.3 支柱三：安全 AI 运维网关（Agentic Ops Gateway）

- **RBAC 优先**：所有 AI 助手与 MCP 工具调用沿用当前用户身份与 RBAC 矩阵，未授权即拒绝。
- **只读工具 + 受控写通道**：观测类 MCP 工具默认只读；一切写操作必须以 ChangePlan 提交，经审批状态机（draft → pending → approved → executing → executed / failed / rejected）闭环后才执行。
- **变更影响面分析（Blast-radius Analysis）**：ChangePlan 附带受影响工作负载/节点/GPU 卡/依赖服务的评估结果。
- **审计日志（Audit Log）**：AI 触发、人工审批、实际执行全量落审计。

### 2.4 当前落地状态（2026-12，已按源码核对）

以下能力已在社区版代码中实现并有测试覆盖，可在文档与对外材料中表述为现状：

- **RBAC 统一收口**：`pkg/middleware/rbac.go` 的 `RBACMiddleware` 承担声明式策略校验；AI 助手与 MCP 工具调用复用同一套 `rbac.CanAccess` 权限语义（`pkg/ai/tool_authorization.go`），聊天与 MCP 两个入口不存在权限分叉。
- **MCP 只读工具 + GPU 工具**：`/api/v1/mcp` Streamable HTTP 端点，六组只读工具（核心资源、工作负载、Pod、访问性、指标、GPU 五件套）外加 ChangePlan 计划工具族；每用户每分钟限速（默认 60，设置可调），每次调用落 `MCPAuditLog`（`pkg/mcpserver`）。
- **ChangePlan 审批状态机**：CREATED → PENDING → APPROVED → APPLYING → APPLIED / FAILED（另有 REJECTED / EXPIRED）；一次性审批 token 常时比对 + CAS 原子消费（重放必败）、创建者不得自批、每步服务端 dry-run 前后快照、TTL 过期、审批与执行事件推送通知渠道（`pkg/changeplan/service.go`）。
- **BlastRadius 影响面分析**：步骤级与计划级量化（命名空间 / 工作负载 / 节点 / 受影响 GPU 请求数），low→critical 四级风险分级，破坏性步骤横跨多命名空间自动升一级（`pkg/changeplan/blast_radius.go`）。
- **GPU FinOps 报告闭环（发现→计价→建议→审批处置）**：Namespace 维度静态归属（含 MIG 切片与共享卡多 Owner）+ DCGM 浪费识别（`fully_idle` / `zombie_alloc`）+ 多卡单用（skew）+ vLLM/SGLang 推理指标；无 Prometheus/DCGM 时优雅降级为静态归属并明示原因（`pkg/gpu/finops.go`、`pkg/prometheus/gpu_metrics.go`）。浪费与诊断 Finding 附带 schema 合法的 `SuggestedChangePlan`，一键提交 ChangePlan 审批后释放——处置闭环即此，而非页内直改。
- **GPU 计价与成本分摊（单集群）**：按卡型号参考时薪计价（H100/H800/GH200/B200/A100/A800/L40(S)/A40/V100/L4/A10/T4，未知型号回退默认价），`USD`/`CNY` 双币种，`?hourlyRate=` 可整体覆盖单价；按团队标签分摊成本与浪费（优先级 `kube-osprey.io/team` > `team` > `owner` > `cost-center` > `app.kubernetes.io/part-of`，无标签归 `unassigned`）；单集群 CSV/JSON 导出（`GET /gpu/finops/export?format=csv|json`）；全局「FinOps 金额显示」开关（`finopsCostDisplayEnabled`，默认开）关闭时成本字段清零、CSV 去掉计价列、释放计划仅描述卡与利用率，卡数与利用率不受影响（`pkg/gpu/finops_cost.go`、`pkg/gpu/finops_export.go`）。
- **变更单全生命周期通知**：`plan_pending` / `plan_approved` / `plan_rejected` / `plan_applied` / `plan_failed` 五类事件推送通知渠道；飞书发交互卡片（风险着色标题 + 影响面字段 + 直达按钮）、Slack 发 Blocks、钉钉/企微发结构化 markdown；配置 `KUBE_OSPREY_EXTERNAL_URL` 后消息携带 `/change-plans?planId=` 绝对直达链接，未配置时降级为相对路径提示（`pkg/notify/notify.go`、`pkg/changeplan/service.go`）。审批动作仍在 UI 完成，IM 消息为单向通知。
- **因果诊断引擎**：Xid 指纹分级（硬件/软件双向防误判）、NCCL 多 rank 聚合与头号嫌疑定位、推理引擎零侵入识别（镜像/命令/环境变量）、启动耗时五阶段分解（`pkg/gpu/causal.go`、`pkg/gpu/diagnosis.go`）；日志指纹按 Namespace 逐个校验 `pods/log`，无权限则零调用。
- **通用 K8s 健康诊断**：`pod_oom_killed`（critical）、`service_no_endpoints` / `workload_degraded`（warning）等检查覆盖容器 OOMKilled、Service 无可用 Endpoints 与工作负载副本缺口（`pkg/system/health.go`）；风险项支持一键「AI 排查」（携带检查上下文启动 AI 助手）与「查看日志」（定位到 Pod 的检查项跳转日志中心并预置过滤）。
- **拓扑视图**：基于同步引擎快照绘制 owner/selector/配置/存储关系；节点与 Pod 健康着色（healthy/warning/error）、容器重启角标（≥10 次高亮）、`_all` 全命名空间视图、超过 5000 对象截断并提示改选单命名空间、「仅看异常」过滤、点击对象打开排障抽屉并可继续发起 AI 排查（`pkg/syncengine/store.go`、`ui/src/pages/topology.tsx`）。
- **AI Chat 体验与稳定性**：助手创建变更计划后聊天流内渲染结构化跳转卡片（计划标题、风险等级、影响面摘要，直达 `/change-plans?planId=`）；读类工具输出统一 24KB 截断保护并提示缩小范围（`pkg/ai/tool_resource_execution.go`）；Provider 瞬时错误（429/502/503/504、超时、连接重置）按退避自动重试，已开始流式输出则不重试（`pkg/changeplan/chat_router.go`、`pkg/ai/provider_retry.go`）。
- **管理员 MCP 审计查询**：「系统设置 → 审计日志 → MCP 工具调用」面板分页检索全部 MCP 工具调用，按用户/工具名/集群/成功与否过滤，对应 `GET /api/v1/admin/mcp-audit-logs`（仅管理员，`pkg/mcpserver/audit_handler.go`）。
- **离线 Snapshot Eval**：`pkg/gpu/eval_test.go` 14 场景（含健康集群零误报守门、RBAC 拒绝路径零日志调用断言、SuggestedPlan schema 全量校验、TGI 推理 TTFT 劣化），未全过即测试失败；`pkg/scheduler`、`pkg/notifypoller`、`pkg/alertmanager` 等关键路径配套单元测试。
- **一键本地 GPU Demo**：`scripts/kind-gpu-demo.sh` 在 kind 集群注入模拟 GPU 机队与 mock Prometheus/DCGM 数据（无需真实 GPU/驱动），一键复现 Xid、NCCL、排队、浪费等演示场景。

以下能力**尚未实现**，属于后续商业化深度扩展，禁止表述为现状：

- 跨集群汇总 FinOps 账单报表、预算基线与闲置 GPU 定时自动回收策略引擎（单集群计价、团队标签分摊、CSV/JSON 导出与浪费一键释放 ChangePlan 已实现，见上）；
- IM 端内回调免登审批与多级审批 SLA（当前 IM 消息为单向富文本通知：飞书交互卡片 / Slack Blocks / 钉钉 / 企微 markdown，卡片按钮仅携带 `?planId=` 直达链接跳转 UI，审批动作仍在 KubeOsprey 界面完成）；
- SIEM 审计外推、企业身份源（多 IdP / 组映射 / 账号生命周期）等（详见 3.2）。

## 3. Open-Core 商业化切分边界

切分原则：底座与核心诊断/网关能力开源，企业治理深度与规模化能力付费。

### 3.1 社区开源版（Apache-2.0）

- 标准 K8s 控制台基座：多集群接入、资源管理、日志/终端、Helm、全局搜索、Kube Proxy。
- GPU 归属与基础洞察：卡级映射、GPU 拓扑、基础利用率与闲置识别；单集群型号参考计价（USD/CNY）、团队标签成本分摊、CSV/JSON 导出与全局金额显示开关。
- AI 助手与 MCP 服务器（只读工具 + 管理员审计查询面板）、ChangePlan 基础审批流与全生命周期 IM 通知（富文本卡片 + 直达链接）。
- 基础 RBAC（角色 × 集群/命名空间）、基础审计日志（本地存储与查询）。
- OIDC / LDAP 登录（单 IdP），以及 OAuth、本地账户、MFA、Passkey。
- 单集群 Prometheus/DCGM 接入与优雅降级。

以上社区版条目均已实现（落地细节与证据文件见 2.4）。

### 3.2 企业商业版（Enterprise）

以下均为后续商业化深度扩展，当前未实现（2026-12 状态核对），不得在文档或宣传中表述为已有能力：

- **高级 RBAC 矩阵**：多维度策略即代码、审批联动、自定义维度与策略继承。
- **审计增强**：长期留存、导出、外部 SIEM 推送。
- **企业身份源**：OIDC/LDAP 多 IdP、组映射与账号生命周期管理、SSO 管理后台。
- **审批流深度集成**：IM 端内回调免登审批（在 IM 卡片内直接批准/拒绝）、工单系统对接、多级审批、审批 SLA 与升级策略。
- **成本报表与自动回收策略**：跨集群汇总账单、预算基线、闲置 GPU 自动回收策略引擎（建议/自动执行均过审批）。
- **诊断高级规则包与企业定制**：行业诊断模板、私有 Snapshot Eval 评测集定制。

> 落位原则：把"用得起来"的部分留在社区（单集群、单 IdP、基础审批），把"规模化与合规"的部分放进企业版（多维 RBAC、SIEM、多级审批、跨集群成本与自动回收）。

## 4. 产品减法清单与信息架构原则

### 4.1 信息架构（IA）原则

- **默认首屏面向 AI 算力健康 / 浪费 / 排障与 AI 运维**：GPU 洞察、诊断结果、Agent 会话与待审批 ChangePlan 优先曝光。
- **传统 K8s 资源管理退居二级导航（Cluster Explorer）**：不再为新的资源类型横向堆砌 CRUD 列表/详情页。
- 首屏信息密度原则：一屏回答"我的算力健康吗？谁在浪费？哪里在出事？AI 建议做什么？"

### 4.2 减法清单（已拍板）

| 减法项 | 说明 |
| --- | --- |
| 下线 Karmada 只读视图 | 移除 Karmada 视图及其代码路径；多集群能力收敛为本集群直连 + 可选 Cluster Agent 反向隧道，不维护联邦控制面逻辑 |
| 停止"内置页面 + 独立插件包"双轨前端 | 同一能力不再维护两套 UI；插件体系仅保留 SDK 固定的前端联邦契约（`@kite-dev/plugin-sdk`、`kite_plugin_*`、`kite-plugin-*` i18n 命名空间、宿主名 `kite`），历史 `requires.kite` 等垫片已移除，不再新增双轨投入 |
| 不新增重型联邦/异构调度控制面 | 不引入或维护 Karmada / Volcano / HAMi 控制面逻辑 |
| 不新增泛化 CRUD 页面 | 新资源面仅在服务三大支柱时按需呈现于 Cluster Explorer |

## 5. AI 工程质量与评测标准

三大硬性标准，适用于所有诊断规则、AI 助手与 MCP/Agent 能力：

1. **Snapshot Eval（离线故障现场评测集）**
   - 诊断规则与 Agent 行为必须有离线快照测试集：从真实故障收集 Events、日志片段、指标序列、调度队列状态，脱敏后固化为 fixture；
   - 修改诊断逻辑必须跑 Eval 防回归；新增诊断能力必须先补快照用例再合入。
2. **Graceful Degradation（降级保证）**
   - 每个依赖外部数据源（Prometheus、DCGM Exporter、调度器 API 等）的功能必须定义明确的降级行为与 UI 提示；
   - 数据源缺失不得导致功能整体不可用、报错刷屏或误报诊断结论。
3. **ChangePlan 闭环（写操作 100% 审批）**
   - 任何 AI/Agent 发起的写操作（含 MCP 工具）必须走 ChangePlan 审批状态机，严禁旁路直接执行；
   - 提交、审批、执行、结果全量审计；变更默认附带影响面分析。

补充准入要求：诊断结论必须附带证据链（可回溯到原始 Events/日志/指标）；Agent 工具默认最小权限、只读优先。

## 6. 文档关系

| 文档 | 定位 |
| --- | --- |
| `PRODUCT-SPEC.md`（本文） | 产品路线与架构规范的唯一事实源 |
| [AGENTS.md](./AGENTS.md) | 工程协作约定与架构红线摘要（本文的工程投影） |
| [README.md](./README.md) / [README_zh.md](./README_zh.md) | 对外产品介绍与快速上手 |
