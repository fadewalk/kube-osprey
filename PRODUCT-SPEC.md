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

## 3. Open-Core 商业化切分边界

切分原则：底座与核心诊断/网关能力开源，企业治理深度与规模化能力付费。

### 3.1 社区开源版（Apache-2.0）

- 标准 K8s 控制台基座：多集群接入、资源管理、日志/终端、Helm、全局搜索、Kube Proxy。
- GPU 归属与基础洞察：卡级映射、GPU 拓扑、基础利用率与闲置识别。
- AI 助手与 MCP 服务器（只读工具）、ChangePlan 基础审批流与基础通知渠道。
- 基础 RBAC（角色 × 集群/命名空间）、基础审计日志（本地存储与查询）。
- OIDC / LDAP 登录（单 IdP），以及 OAuth、本地账户、MFA、Passkey。
- 单集群 Prometheus/DCGM 接入与优雅降级。

### 3.2 企业商业版（Enterprise）

- **高级 RBAC 矩阵**：多维度策略即代码、审批联动、自定义维度与策略继承。
- **审计增强**：长期留存、导出、外部 SIEM 推送。
- **企业身份源**：OIDC/LDAP 多 IdP、组映射与账号生命周期管理、SSO 管理后台。
- **审批流通知集成**：IM/工单系统深度集成、多级审批、审批 SLA 与升级策略。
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
| 停止"内置页面 + 独立插件包"双轨前端 | 同一能力不再维护两套 UI；插件体系仅保留既有 SDK 外部契约兼容（`requires.kite` 等），不再新增双轨投入 |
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
