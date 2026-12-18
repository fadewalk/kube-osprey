# 为什么 AI 团队不需要又一个重型 K8s PaaS：单二进制搞定 GPU 浪费排查与 FinOps 成本治理

中小 AI 团队的 GPU 困境几乎都长一个样：几十张卡、几个 Namespace、若干训练与推理负载，然后某一天有人问「我们的卡都花在哪了？有多少在空转？」。为了回答这个问题去部署一套多集群管理平台、装一堆 Agent、再搭一条指标管道，往往比问题本身更贵。

KubeOsprey 的回答是：**一个二进制、零侵入、只读观察 + 审批式处置**。本文从源码层面拆解 GPU FinOps 能力是如何在 [`pkg/gpu/finops.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/finops.go) 与 [`pkg/prometheus/gpu_metrics.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/prometheus/gpu_metrics.go) 里落地的，以及为什么这套设计天然不需要重型 PaaS。

## 一份报告回答两个问题

`GET /gpu/finops`（`pkg/gpu/finops.go` 的 `GetFinOps` → `pkg/gpu/service.go` 的 `BuildFinOps`）输出的 `FinOpsReport` 只回答两件事：

1. **GPU 预算花在哪了** —— 静态归属部分：每个 Namespace 申请了多少张卡、落在哪些节点、什么卡型、占全集群可分配卡量的百分比（`buildFinOpsStatic`）。
2. **有多少在被浪费** —— 动态部分：基于 Prometheus/DCGM 窗口均值的闲置卡、僵尸占卡（`zombie_alloc`）、多卡单用（Multi-GPU Skew）与 vLLM/SGLang 推理服务指标。

静态部分只依赖 Kubernetes API：节点 allocatable、Pod 的容器级 accelerator limits、节点摆放与卡型标签。它**永远有值**——这一点是后面「优雅降级」的基础。

## 浪费的三种形态与判定阈值

`pkg/prometheus/gpu_metrics.go` 的 `GetIdleGPUCandidates` 把「浪费」拆成两类可判定的信号：

| 形态 | 判定 | 建议动作 |
| --- | --- | --- |
| **整卡闲置** `fully_idle` | 窗口平均 SM 利用率 ≤ 阈值（默认 15%），且 framebuffer 占用 ≤ 256 MiB（`gpuFullyIdleMemLimitMiB`）——真实 CUDA context 远超这个数，低于它意味着根本没有负载落卡 | 移出资源池、节点缩容，或把排队任务调度上来 |
| **僵尸占卡** `zombie_alloc` | 利用率 ≤ 阈值，但显存被占用——负载持有卡却不计算 | 重启或缩容该负载，排查僵死进程 |
| **多卡单用** Skew | Pod 申请 ≥2 张卡，窗口内至少一张卡均值 >50%、至少一张 ≤10%（`pkg/gpu/finops.go` 的 `skewBusyUtilPct`/`skewIdleUtilPct`） | 通常是数据管道或并行配置没吃满卡，减卡或修代码 |

DCGM 数据按物理卡归并（`gpuCardKey`：有 UUID 用 UUID，否则 node+gpu index），并且容忍各版本 dcgm-exporter 的标签差异——节点标签尝试 `node`/`hostname`/`Hostname`/`kubernetes_node`/`instance`，Pod 标签尝试 `pod`/`exported_pod`/`podname`（`firstLabel` 系列）。这意味着不同集群的 exporter 配置不一致时归并依然正确。

## MIG 与共享卡：归属不丢人

卡级归属在 `pkg/gpu/handler.go`：

- `acceleratorLimit` 汇总容器 limits 里**所有** accelerator 资源名：整卡键（`nvidia.com/gpu`、`amd.com/gpu` 等）加上全部 `nvidia.com/mig-*` 切片，所以 MIG 集群的申请量不会被少算。
- `buildNodeGPU` 对 MIG-only 节点（`mig.strategy=single`）把每个 profile 的切片聚合成 capacity/allocatable，混合策略下整卡与切片各自计数。
- 时间片共享/vGPU 场景（包括 HAMi）：一张卡多个占用者全部保留在 `Owners` 列表并打上 `VGPU` 标记，第一占用者仅作为向后兼容的 primary。因此「已分配 > 物理卡数」被如实呈现为虚拟化的正常结果，而不是统计错误。

## 无 Prometheus 时的优雅降级

这是最体现「轻量」哲学的一处。`BuildFinOps` 的行为：

- 集群没配 Prometheus：报告打上 `dcgmAvailable=false` 与 `degradedReason`（"prometheus is not configured for this cluster; showing static allocation only"），静态归属表照常返回。
- Prometheus 在但 exporter 缺 DCGM 序列：同样降级，reason 取自查询 warning。
- 单条查询失败：只进 `notes`，不炸整个报告（`mergeProm` 把每个错误折叠成一条 note）。
- 所有集合字段降级时序列化为 `[]` 而非 `null`——前端不需要写空值分支。

同样地，窗口参数走白名单（`5m`…`7d` 共 10 档，`resolveGPUWindow`），未列出的值在进入 PromQL **之前**被拒绝，杜绝了把未受信输入拼进查询表达式的注入面；节点过滤参数还要过一道严格的 K8s 节点名正则（`gpuNodeNamePattern`）。

## 从「发现浪费」到「回收浪费」的闭环

诊断侧（见[因果诊断深挖](./causal-diagnosis-eval)）的每个 Finding 可以携带 `SuggestedChangePlan`——预填好的修复步骤，工具名与参数严格对齐 `pkg/ai` 的 plan-mutation 工具 schema，前端可以原样 `POST /api/v1/change-plans`：

- 硬件故障（如 Xid 79）→ `patch_resource` 给节点打 `spec.unschedulable=true`（等价 `kubectl cordon`）；
- 僵死 rank / CUDA OOM → `delete_resource` 删 Pod 让控制器重建。

也就是说，「释放这张浪费的卡」永远是一次**经过审批状态机的变更**（见 [MCP 安全网关深挖](./mcp-changeplan-safety)），而不是诊断页里一个直接执行的按钮。这就是单二进制形态下安全的成本治理闭环。

## 与重型 PaaS 的成本对比

| 维度 | 重型 GPU PaaS | KubeOsprey |
| --- | --- | --- |
| 部署面 | 控制面 + 每节点 Agent + 指标管道（常含调度器改造） | 单二进制；可选 cluster-agent 反向隧道；Prometheus/DCGM 可选 |
| 侵入性 | 设备插件替换、内核参数、调度器扩展 | 零侵入：只读 Discovery/Dynamic Client + 已有 exporter 序列 |
| 数据缺失行为 | 组件不齐整页报错 | 静态归属始终可用，动态部分明示降级原因 |
| 变更安全 | 依赖平台自身权限模型 | 每个修复动作过 ChangePlan 审批 + 影响面分析 + 审计 |

## 上手路径

1. 按 [Prometheus 设置](../config/prometheus-setup) 给集群接上 Prometheus（已装 dcgm-exporter 的集群直接可用）；不接也能用静态归属。
2. 打开 GPU 页的 FinOps 视图（见 [GPU 与加速卡](./gpu)），选择窗口与利用率阈值。
3. 对 waste 候选走变更计划处置：[变更计划](./change-plans)。
4. AI 助手 / MCP 客户端可通过 `get_gpu_finops` 只读工具拿到同一份报告（见 [MCP 服务器](./mcp-server)）。
