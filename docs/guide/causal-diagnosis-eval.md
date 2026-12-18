# 无侵入解析 NVIDIA Xid 与 NCCL 卡死：证据链因果诊断引擎与离线 Snapshot Eval 评测体系

训练集群半夜挂掉时的经典排查路径是：节点条件 → 事件 → 容器退出消息 → 日志 → DCGM 指标，一路人肉 grep。KubeOsprey 把这条路固化为一个**确定性因果引擎**——只读公开 Kubernetes 状态与既有指标序列，输出带证据链的结构化 Finding，并为每条规则配上离线快照评测，防止诊断逻辑回归。本文拆解 [`pkg/gpu/causal.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/causal.go)、[`pkg/gpu/diagnosis.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/diagnosis.go) 与评测集 [`pkg/gpu/eval_test.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/eval_test.go)。

## 设计原则：证据链先于结论

诊断入口是 `buildDiagnosis`（`pkg/gpu/diagnosis.go`）——对共享集群快照（节点、GPU Pod、事件、排队、调度器状态）做单遍规则扫描。产出的每条 `Finding` 携带：

- 稳定的 `code`（如 `xid_hardware_fault`、`nccl_collective_stall`）与 `rootCauseCategory`（`hardware_fault`/`software_cuda_error`/`memory_exhaustion`/`collective_timeout`/`inference_capacity` 等）；
- **原始证据** `evidence[]`：调度器原话、Node Condition 消息、事件文本、日志指纹——从不转述掉（`FindingEvidence` 保留 kind/ref/message/count/lastSeen）；
- `advice`（一句人话修复建议）与 `actions`（UI 本地化的下一步代码）；
- 可选 `suggestedPlan`：预填的 ChangePlan 步骤（见下）。

规则层覆盖：节点 NotReady/健康条件/隔离、GPU allocatable 归零（设备插件未起）、GPU 标签节点无扩展资源、驱动版本漂移、排队归因（InsufficientGPU/TaintMismatch/SelectorMismatch/Unschedulable）、Pod 失败（CrashLoopBackOff/OOMKilled 等）、硬件关键词事件、Kueue 队列停止与积压、Volcano gang 不完整。数量有硬顶（100 条 Finding、每条 6 条证据），防止大集群刷屏。

## Xid 分类：12 个指纹码与「硬件优先」原则

`pkg/gpu/causal.go` 内置 NVIDIA Xid 指纹字典（`xidFingerprints`），按修复路径分两类：

| 类别 | 码 | 语义 | 处置方向 |
| --- | --- | --- | --- |
| 硬件故障（`hardware_fault`） | 48、63、64 | 双位 ECC / 行重映射失败与降级 | 隔离节点 + 硬件工单 |
| | 74 | NVLink 错误 | 隔离节点 |
| | 79 | GPU 掉出 PCIe 总线 | 隔离节点 + 工单 |
| | 95 | GSP 微控制器故障 | 隔离节点，等待复位/换卡 |
| 软件/CUDA（`software_cuda_error`） | 13、31、43、45 | 图形引擎异常 / MMU 页错误 / 用户态提交失败 / 抢占清理卡死通道 | **明确告知硬件无恙**，修算子/内核与边界，重启任务 |

提取用单条正则 `(?i)\bXid\b[\s:]*\(?(\d+)\)?`，扫描五类现场：Node Conditions、K8s 事件、容器终止消息、Pod 日志尾、DCGM `DCGM_FI_DEV_XID_ERRORS` 计数。未收录码合成一条谨慎的 warning（`unknown_xid`），建议查官方手册再定性。

两条防误判规则：

1. **混报时硬件赢**：同一段文本同时提到硬件码与软件码时，根因记 `hardware_fault`——操作者无论如何都应把节点当嫌疑处理；
2. **软件码不冤枉节点**：Xid 31 这类 CUDA 程序错误的 Finding 不携带 node 字段、不建议 cordon，advice 里明说「硬件没问题」。

硬件类 Finding 自动附带 `suggestedPlan`：`patch_resource` 给节点打 `spec.unschedulable=true`（cordon 等价物），参数严格对齐 plan-mutation 工具 schema，一键提交[变更计划](./change-plans)审批。

## NCCL 卡死：跨 Pod 聚合与「头号嫌疑 rank」

日志只提炼**指纹**，原文不出函数（`fingerprintLog`）：Xid 码、CUDA OOM 标记（`cuda out of memory`、`torch.OutOfMemoryError` 等）、NCCL 模式。NCCL 模式分强弱：

- 强：`nccl_error`（NCCL …error/invalid usage/unhandled/remote process exited）、`collective_watchdog_timeout`（watchdog caught collective operation timeout）、`nccl_socket_timeout`；
- 弱：`connection_reset by peer`、`socket error`——单独出现不定罪。

`ncclFindings` 把指纹按工作负载聚合成 `rankSignal`，满足任一条件才产出**一条** `nccl_collective_stall`：

1. ≥2 个 rank 有强指纹；
2. 强指纹 ≥1 且 rank 间重启次数差 ≥2（有的 rank 反复死、有的还活着）；
3. 强 ≥1 + 弱 ≥1 且有利用率数据时所有卡均值 <5%（集体空转）。

头号嫌疑（ringleader）= 重启最多、并列时利用率最低的 rank，证据链逐 rank 列出 `restarts/nccl 标签/avgUtil/node`，建议计划是删除该 Pod 让控制器重建。DCGM 窗口均值参与判定，但没有 Prometheus 时纯日志分支同样工作。

## RBAC 门控的日志指纹

日志拉取（`collectLogFingerprints`）在**每个 Pod 的 Namespace 上单独校验** `pods/log` 权限（`rbac.CanAccess`）：无权限则跳过并计数，**日志 API 一次都不会被触碰**；报告 note 写明「N 个 Pod 因缺少 pods/log 权限被跳过」，相关 Finding 标 `logsChecked=false`。采样有预算：只拉有嫌疑的 Pod（失败/重启/未就绪/已被硬件或 NCCL Finding 牵连的加权排序），至多 8 个、每个 80 行 16KiB 尾部、并发 4、单次 3 秒超时。共享快照只含公开状态，**用户级富化结果按请求现算、绝不回写缓存**——一个用户的日志视野不会泄漏进另一个用户的报告。

## 顺带的能力：启动耗时分解与推理引擎识别

同一引擎还做两件零侵入的事：

- **启动分解**：从 Pod conditions 与 kubelet 事件（Pulling/Pulled/ErrImagePull）重建 `scheduling_wait → image_pull → init_container → model_load → container_start` 时间线，>180s 出 info、>300s 出 warning，并指出主导阶段；
- **推理引擎识别**：只看镜像/命令/参数/环境变量前缀识别 vllm/sglang/tgi/ollama（无 exec、无 sidecar），并从 `--model` 等参数提取模型名。于是 CUDA OOM 的 advice 能精确到「调低 vLLM 的 `--gpu-memory-utilization`（如 0.85）或封顶 `--max-model-len`，模型 qwen-72b」这种程度；KV cache >90%/98%、TTFT >2s、TPOT >0.2s 的服务健康阈值也在此层（指标来自 `pkg/prometheus/gpu_metrics.go` 的 vLLM/SGLang 序列）。

## Snapshot Eval：13 个离线故障现场

诊断规则最大的敌人是回归与误报。[`pkg/gpu/eval_test.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/eval_test.go) 的 `TestDiagnosisEvalSuite` 用纯内存 fixture（节点/Pod/事件/日志文本/DCGM 卡/推理指标，`enrichOffline` 走与生产完全相同的富化管线，日志 fetcher 注入假实现并**计数调用次数**）固化了 13 个场景：

| # | 场景 | 断言要点 |
| --- | --- | --- |
| S1 | `xid79_hardware_drop_cordons_node` | Xid 79 → critical 硬件故障 + schema 合法的 cordon 计划 |
| S2 | `xid31_software_cuda_not_hardware` | 软件码**绝不**上报硬件故障、不 cordon、明说硬件无恙 |
| S3 | `nccl_multirank_training_stall` | 4 rank 聚合成一条 finding，ringleader=重启最多的 worker-0，计划删它 |
| S4 | `vllm_kv_cache_saturated` | KV 95% + 排队 → critical，advice 含具体参数 |
| S5 | `vllm_cuda_oom_param_advice` | 镜像识别 vllm、参数提取模型名，advice 引用两者 |
| S6 | `zombie_alloc_vs_busy_computation` | 僵尸卡入列，同节点 88% 利用率的卡**不**入列 |
| S7 | `multi_gpu_skew_single_card_working` | 4 卡只驱动 1 卡 → skew；4 卡全忙的不算 |
| S8 | `startup_stuck_image_pull` | 启动分解主导阶段 = image_pull（含 ImagePullBackOff 细节） |
| S9 | `no_prometheus_graceful_degrade` | 无 Prometheus：静态归属保留、降级原因人话、集合为 `[]` 非 null |
| S10 | `no_pods_log_rbac_safe_degrade` | 无 `pods/log` 权限：**日志 API 调用次数必须为 0**，`logsChecked=false`，note 说明 |
| S11 | `kueue_quota_blocked` | 配额超限 + ClusterQueue 停止同时上报（workload 级 + 队列级） |
| S12 | `healthy_cluster_zero_false_positives` | **健康集群零 finding、零浪费信号**——防误报守门员 |
| S13 | `tgi_ttft_degraded` | TGI 引擎从镜像识别，TTFT 5.2s → warning |

三个贯穿全程的机制：

1. **`validateSuggestedPlans`**：报告中每个 `SuggestedPlan` 的工具名必须在 plan-mutation 集合内，参数按各工具 schema 校验（patch 是合法 JSON、Pod 删除带 namespace……）——保证「一键提交变更计划」永远可用；
2. **误报守门**：S12 是硬性零误报基线，健康集群必须安静；
3. **通过率汇总**：套件输出 `EVAL SUMMARY: n/13 scenarios passed`，未全过即失败。

这套评测同时覆盖了 FinOps 侧（S6/S7/S9/S12），所以[GPU FinOps](./gpu-finops-case)的判定阈值与降级行为也在同一防回归伞下。修改任何诊断规则前先跑 `go test ./pkg/gpu -run TestDiagnosisEvalSuite`，是本仓库的硬约束之一（见 [PRODUCT-SPEC](https://github.com/fadewalk/kube-osprey/blob/main/PRODUCT-SPEC.md) 第 5 节）。

## 与安全网关的衔接

诊断是只读的；修复全部走审批：`get_gpu_diagnosis` 是 MCP 面上的只读工具（见 [MCP 安全网关深挖](./mcp-changeplan-safety)），`suggestedPlan` 提交后经过 dry-run、影响面分析与一次性 token 的 ChangePlan 状态机才落地。证据链 + 审批链，合起来就是 AI SRE 的完整闭环。

日常使用入口见 [GPU 与加速卡](./gpu)；Prometheus/DCGM 接法见 [Prometheus 设置](../config/prometheus-setup)。
