# GPU 与加速卡

GPU 页回答五个问题，而且只回答这五个：

1. **哪张卡现在归哪个 Pod** —— 不是「这个节点有几张卡」，而是具体到卡号与容器。
2. **这台机器为什么不能用** —— 把 NVIDIA NVSentinel、node-problem-detector 写进 Node Conditions 的结论原样呈现，不重新发明健康判定。
3. **排队的 GPU 任务卡在哪一步** —— 直接取调度器给出的原因，归类成四种可操作的结论。
4. **算力预算花在哪、有多少在被浪费** —— Namespace 维度的静态分配，加上基于 Prometheus/DCGM 的僵尸占卡与多卡单用识别。
5. **训练/推理故障的根因是什么、怎么修** —— 跨层因果诊断把 Xid、日志指纹、NCCL、启动耗时串成一条证据链，并可一键生成修复变更计划。

它是一层**只读观察面**：不分配卡、不切分卡、不驱逐 Pod、不重置 GPU。这些事已经有专门的组件在做，重复造一遍只会比它们做得差。修复动作走[变更计划](./change-plans)的人工审批，而不是在诊断页里直接动手。

## 快速开始

不需要安装任何东西。节点只要上报了扩展资源，页面就有内容：

- NVIDIA：`nvidia.com/gpu`（nvidia-device-plugin 或 GPU Operator 提供）
- AMD：`amd.com/gpu`（amd-device-plugin 提供）

进入 **算力资源** 菜单即可。菜单默认可见，若你的侧边栏是旧版本配置，页面右上角会提示「侧边栏配置有更新」，点击应用即可带出这一项；也可以直接访问 `/gpu`。

::: tip 与 HAMi 共存
节点如果装了 HAMi，扩展资源名仍然是 `nvidia.com/gpu`，本页照常工作。HAMi 把一张卡切给多个 Pod 时，会出现多个 Pod 指向同一张卡，这时页面上的「已分配」会大于物理卡数——这是虚拟化的正常结果，不是统计错误。
:::

## 页面怎么读

![GPU 与加速卡](/screenshots/gpu.png)

### 顶部四个数

| 指标 | 含义 | 什么时候要盯 |
| --- | --- | --- |
| 加速卡总数 | 所有 GPU 节点的 `nvidia.com/gpu` 容量之和 | 与采购/配额对账 |
| 已分配 | 被 Pod 占用的卡数（含虚拟化切片） | 利用率长期低于 50% 说明资源闲置 |
| 空闲卡 | 容量减已分配 | 空闲很多但仍有任务排队，去下面看归因 |
| 排队 GPU 任务 | 有 GPU 请求但未调度的 Pod 数 | 大于 0 就要看具体原因 |

### 节点卡片

每台 GPU 节点一张卡：

- **卡格**：一行方块，一格一张卡。实心=被占用，虚线=空闲。
  - 深色实心：归属来自 device plugin 写入的 GPU UUID，**精确**。
  - 浅色实心：Pod 只声明了数量（如 `nvidia.com/gpu: 2`），**推断**。
- **占用清单**：`#卡号 命名空间/Pod`，右侧标签标明该条归属是精确还是推断。
- **健康条件**：非标准的 Node Condition（`Ready`、`MemoryPressure` 这类通用条件不显示）。红色代表这条条件当前表示故障，灰色代表当前状态正常。
- **Taint**：只显示 `NoSchedule` / `NoExecute`，因为只有这两种真的会把 Pod 挡在外面。
- **驱动 / CUDA**：来自节点标签，便于判断镜像兼容性。

`已隔离` 标记表示节点被 cordon 或带 `NoSchedule` taint——这正是 NVSentinel 自动隔离故障卡的方式，所以这个标记通常意味着「上游组件已经处理过了」。

### 排队归因

| 原因 | 调度器原话特征 | 该做什么 |
| --- | --- | --- |
| 卡不够 | `Insufficient nvidia.com/gpu` | 扩容、排队等待，或改用更小的切片 |
| Taint 不匹配 | `untolerated taint` | 节点被隔离或专用了，检查是否该加 toleration |
| 选择器不匹配 | `didn't match Pod's node affinity/selector` | 标签打错，或目标节点池没卡 |
| 节点不可调度 | `node(s) were unschedulable` | 节点被 cordon，或全部 NotReady |
| 其他原因 | 以上都不是 | 表格里保留了调度器原文，直接读 |

**这一列不做二次解读**：右侧「调度器消息」是原文，任何归类都可能简化事实，原文永远在。

## 归属是怎么算出来的

Kubernetes 只把加速卡当成**计数型扩展资源**：节点说「我有 8 张」，Pod 说「我要 2 张」，中间没有卡号。所以卡级归属必须自己补，两条路径：

1. **UUID 精确绑定**（优先）。nvidia-device-plugin 在分配卡后，会把具体 UUID 写进容器环境变量 `NVIDIA_VISIBLE_DEVICES`（AMD 对应 `AMD_VISIBLE_DEVICES`）。读到 UUID，就能把 Pod 钉到确定的卡上。
2. **按数量推断**（兜底）。Pod 没拿到 UUID（用了 `all`、或老版本 device plugin、或被 HAMi 接管），只能按「已占用槽位之后顺序填」。

::: warning 推断的边界
推断出的卡号是**展示用的槽位**，不代表物理顺序。Kubernetes API 不提供节点内卡的排列信息，本页也不会假装知道。所以推断结果一律标 `推断`，看到它时请把它当「这三张卡里有它一张」，而不是「就是第 0 号卡」。

UUID 与槽位的映射同样如此：拿到 UUID 后，页面用稳定哈希把它映射到 0..N-1 的槽位上，保证同一个 UUID 每次都落在同一格，便于对比两次刷新，但槽位号本身没有物理含义。
:::

## 与其它组件的分工

| 组件 | 负责 | 与本页的关系 |
| --- | --- | --- |
| NVIDIA device plugin / GPU Operator | 让 Pod 能拿到卡 | 提供 `nvidia.com/gpu` 与 UUID 环境变量，是归属的数据源 |
| HAMi | 一张卡切给多个 Pod | 兼容，切片后本页会看到多 Pod 共用一张卡 |
| NVIDIA NVSentinel | 故障检测 + 自动隔离/重置 | 本页读它写的 Conditions 与 Taint，**不重复检测** |
| DCGM Exporter + Prometheus | 温度、功耗、利用率、显存的时间序列 | 本页不画曲线；要趋势去监控页 |
| 调度器（默认或 Volcano） | 决定 Pod 去哪 | 本页读它的失败原因，**不干预调度** |

一句话：**分配归 device plugin 与 HAMi，自愈归 NVSentinel，曲线归 DCGM，这一页负责把三者讲清楚。**

## HTTP API

基础三个接口在下面；`/gpu/scheduling`、`/gpu/diagnosis`、`/gpu/finops` 在各自章节里说明。全部在集群维度，鉴权与其它集群接口一致（登录态 + 当前集群请求头 `X-Cluster-Name`）。

```bash
# 汇总
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/overview

# 节点与卡级视图
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/nodes

# 排队归因
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/gpu/queue
```

`/gpu/nodes` 的返回结构（节选）：

```json
{
  "nodes": [
    {
      "name": "gpu-a100-01",
      "ready": true,
      "schedulable": true,
      "vendor": "nvidia",
      "model": "NVIDIA-A100-SXM4-80GB",
      "capacity": 4,
      "allocated": 3,
      "free": 1,
      "quarantined": false,
      "cards": [
        { "index": 0, "owner": { "namespace": "ml", "pod": "inference-api" }, "attribution": "inferred" },
        { "index": 1, "owner": { "namespace": "ml", "pod": "train-resnet" }, "attribution": "uuid" }
      ],
      "health": [
        { "type": "GpuXidError", "status": "True", "reason": "Xid79", "message": "GPU has fallen off the bus", "problem": true }
      ],
      "taints": [{ "key": "nvidia.com/gpu", "value": "unhealthy", "effect": "NoSchedule" }]
    }
  ]
}
```

字段口径：

- `problem` 由条件名推断：`Ready` / `Healthy` / `Loaded` / `Available` / `OK` 这类名字，`True` 是好消息；其余（`XidError`、`ThermalWarning`…）`True` 就是故障。这是启发式，规则写死在 `pkg/gpu/handler.go` 的 `conditionIsProblem`。
- `quarantined` = 节点被 cordon，或带 `NoSchedule`/`NoExecute` taint。
- `allocated` 来自 Pod 侧的 GPU 请求之和，可能大于 `capacity`（HAMi 切片）。

## 大集群上的表现

1000 节点、数万 Pod 的集群，这一页刻意做三件事：

1. **不额外访问 API Server**。项目本身用 controller-runtime 的 informer 缓存，GPU 模块直接读缓存，不产生 list/watch。
2. **Pod 按节点分桶一次**。归属计算只在「和 GPU 同机」的 Pod 上跑，避免每个 GPU 节点都全量扫一遍 Pod（这是 O(节点数 × Pod 数) 变成 O(Pod 数) 的关键）。
3. **页面 30 秒轮询，不做实时 push**。GPU 占用变化不需要秒级刷新，轮询比长连接更容易在网关后面活下来。

没有 GPU 节点时，模块直接返回空列表，不遍历 Pod。

## 三个典型场景

**训练任务突然 OOM 之外的重启，怀疑某张卡坏了**

节点卡片上出现红色 `Xid79`，同时节点带 `nvidia.com/gpu=unhealthy:NoSchedule` 与「已隔离」——说明 NVSentinel 已经发现并摘掉了这台机器，此时不需要人工再 cordon。要做的是确认受影响 Pod 是否迁移成功。

**卡明明空着，任务却一直 Pending**

看排队归因：如果是「Taint 不匹配」，说明目标节点被隔离或占用；如果是「卡不够」，看是否有碎片——4 张卡给了一个要 4 卡的 Pod 之外，还被两个 1 卡任务占着 2 张，剩 2 张给不了 4 卡的请求。

**两个 Pod 显示用了同一张卡**

大概率是 HAMi 切片或显存共享，属预期。若两者都没有装，检查是否有人用 `NVIDIA_VISIBLE_DEVICES=all` 绕过 device plugin——这种用法不受调度约束，本页只能如实显示冲突。

## 卡属于哪个训练任务

卡归属只到 Pod 名，在真实集群里等于没说：`train-resnet-worker-0` 只是四十个副本里的一个，值班时要的是 `PyTorchJob/train-resnet`。

页面会沿 ownerReferences 逐层往上走，最多四层：

- Pod → ReplicaSet → Deployment（普通服务）
- Pod → Job → CronJob（批处理）
- Pod → Job → JobSet（多模板训练）
- Pod → PyTorchJob / TFJob / RayCluster / RayJob / InferenceService（各家编排器）

关键是走**动态客户端**：只要集群里装了那个 CRD，不用把每个 Operator 的 Go 类型链进来就能读，所以 Kubeflow、KubeRay、JobSet、KServe 是同一套代码。

开销上是「每层、每种 kind、每个命名空间一次 list」，不是「每个 Pod 一次 get」。100 个 Pod 共用 3 个 Job，只有 1 次请求。

读不到时不会报错，而是退到能证明的最上一层：CRD 被删了、RBAC 不够、对象已回收，都会显示 `Job/xxx` 而不是空白。裸 Pod 显示 `Pod/xxx`。

<figure>
  <img src="/screenshots/gpu-workload.png" alt="卡归属到 TrainingRun" />
</figure>

## 队列与成组调度

一个 Pod 卡在 Pending 有三种完全不同的原因，而 Pod 列表一种都看不出来：

1. 集群没有空闲卡（调度器会说 insufficient）
2. 配额没批（Kueue 没给 QuotaReserved）
3. 成组任务人没凑齐（Volcano 的 gang 差一个成员）

`GET /api/v1/gpu/scheduling` 同时读这两套：

- **Kueue**：每个 ClusterQueue 的 flavorsUsage（已用、借用）、pendingWorkloads、admittingWorkloads，以及未准入的 Workload 及其原因；还有 LocalQueue 的持有量
- **Volcano**：每个 PodGroup 的 `status.running` 对 `spec.minMember`，`running < minMember` 就是「凑不齐」

版本不是写死的：先问 discovery 这个 group 的首选版本，再去 list。Kueue 的 `v1beta2` 把 `flavorsUsage` 改成了 `flavorsReservation`，两个键都会试，集群升级不会让页面变空。

集群没装这两个组件是最常见的情况，此时返回空结果加一条说明，不会 500。

## GPU FinOps 与算力浪费洞察

![GPU FinOps 与算力浪费洞察](/screenshots/gpu-finops.png)

`GET /api/v1/gpu/finops` 回答「算力预算花在了哪、有多少卡在被浪费」。报告分两层：

**第一层：Namespace 静态分配（永远有）。** 只依赖 Kubernetes 自身状态：每个 Namespace 的 Pod 一共申请了多少张卡、分布在哪些节点与哪些卡型、占集群可分配卡量的百分比。汇总给出全集群的容量、已申请数与申请率。这一层不需要任何监控组件，装好 KubeOsprey 就能看——它是与租户/团队对账的基准表。

**第二层：浪费识别（需要 Prometheus + DCGM，尽力而为）。** 接上 Prometheus 后，按窗口平均值识别三类浪费：

| 类型 | 判定 | 含义 |
| --- | --- | --- |
| `fully_idle` | 整窗 SM 利用率 ≤ 阈值，且显存几乎未占用 | 卡闲着：把它排给排队任务，或缩容节点 |
| `zombie_alloc` | 整窗 SM 利用率 ≤ 阈值，但显存被 workload 占着 | 僵尸占卡：进程挂着显存不干活，重启或缩掉它 |
| 多卡单用（skew） | 一个 Pod 申请多张卡，窗口内有的卡忙（≥50%）、有的卡闲（≤10%） | 申请了 8 卡只用了 2 卡：改申请量，把省下的卡还给池子 |

参数：`?window=` 支持白名单 `5m/15m/30m/1h/3h/6h/12h/24h/2d/7d`（默认 `1h`），`?utilThreshold=` 取 0–100（默认 15）。白名单之外的窗口直接返回 400，不会被拼进 PromQL。

::: tip 没有 DCGM 时优雅降级
Prometheus 未配置、DCGM 序列缺失或查询失败，报告都不会报错：`dcgmAvailable=false` 并给出 `degradedReason`，浪费相关的计数归零，静态分配部分照常返回。缺监控的集群看到的是「先有基准表，监控接上后再出浪费清单」，而不是一个空页面。
:::

::: tip 关闭金额显示
对于无需按云厂商单价核算成本的自建机房团队，管理员可在「系统设置 → 通用设置」关闭 GPU 成本估算显示：前端面板与 AI 运维总览会隐藏小时/月度估算成本、币种切换与单卡单价设置，CSV/JSON 导出也会同步去掉金额字段，仅保留卡数与算力效率。
:::

## 训练/推理跨层因果诊断

![训练/推理跨层因果诊断](/screenshots/gpu-diagnosis.png)

`GET /api/v1/gpu/diagnosis` 把节点 Condition、Pod 状态、事件、排队与调度状态、Pod 日志、DCGM 指标汇成一份诊断报告：若干条 **Finding**，每条带严重级（critical/warning/info）、稳定 `code`、主体（节点/Pod/上层 workload）和**原样保留的证据**——与排队归因一样，证据不转述。

因果引擎在证据之上做四件事：

1. **NVIDIA Xid 硬件/软件分级。** Xid 码从五处提取：Node Condition、事件、容器终止状态、Pod 日志、DCGM。已知码按字典分级——硬件类（48/63/64/74/79/95，如 ECC 双比特错误、掉卡、NVLink 故障）结论是隔离节点 + 报硬件工单；软件类（13/31/43/45，如越界访问、内核挂起被抢占）结论是修任务代码，硬件无恙不必报修。字典之外的码不猜，标记为「未知 Xid」并建议查 NVIDIA 官方手册后再决定。
2. **受 RBAC 门控的只读日志指纹。** 诊断会对抽样的 GPU Pod 拉取日志尾部做指纹匹配（NCCL 关键字、Xid、OOM 等），拉取前逐命名空间校验当前用户的 `pods/log` 权限，无权限就跳过并在报告里注明跳过数量。指纹只做只读匹配，且逐用户的富化结果不回写共享缓存——A 的日志可见性不会影响 B 看到的报告。
3. **NCCL 慢节点关联。** 按上层 workload 聚合各 rank 的信号：多个 rank 出现强 NCCL 指纹、rank 之间重启次数明显分歧、或 NCCL 报错而所有卡利用率低于 5%，都会归因为「集体通信卡死」，并点名嫌疑 rank（重启最多、利用率最低的那个）——慢节点/坏 rank 会拖着全班健康 rank 一起等。
4. **推理识别与启动阶段拆解。** 自动识别 vLLM、SGLang、TGI、Ollama 引擎并提取模型名；启动慢的 GPU Pod 按阶段拆解耗时：`scheduling_wait → image_pull → init_container → model_load → container_start`（推理 Pod 的「容器启动到 Ready」标为模型加载）。超过 3 分钟记 info，超过 5 分钟记 warning——先看清是拉镜像慢还是权重加载慢，再决定优化哪一段。

每条 Finding 还带 `rootCauseCategory`（`hardware_fault`、`software_cuda_error`、`memory_exhaustion`、`collective_timeout` 等），把「哪里坏了」和「该怎么修」分开展示。

## 从诊断到修复：一键生成变更计划

带修复建议的 Finding 会附带一个预填好的 `suggestedPlan`，目前两类：

- **隔离故障节点**：`patch_resource` 把 Node 的 `spec.unschedulable` 置 true（等价 `kubectl cordon`），后续 drain 与报修由人决定。
- **重启卡死的 Pod**：`delete_resource` 删除 Pod，交给控制器重建一个干净的 GPU 上下文。

计划步骤的 `toolName`/`args` 与 `POST /api/v1/change-plans` 的校验规则完全一致，可原样提交（单个计划最多 20 步）。提交后跳转[变更计划](./change-plans)页，`?planId=` 参数直达审批详情。

::: warning 零侵入原则不变
诊断页本身依然不修改任何集群状态。「一键生成」产出的是一份**待审批的变更计划**：计划的创建者不能审批自己的计划，人工批准之前什么都不会发生，批准执行后还支持回滚。KubeOsprey 在这条闭环里只负责诊断与记账，动手的授权永远在人。
:::


## 与上游 Kite 的差异

- Kite 上游没有 GPU 相关代码，也没有对应页面；社区曾有卡级视图的 PR 提案，最终以「建议做成插件」关闭，未合并。
- KubeOsprey 把它做成**内置模块**而非可安装插件，原因很直接：卡级归属需要后端聚合 Node、Pod、Condition、Taint 四类数据，而 Kite 的插件机制只允许纯前端代码、不能注册后端 API。
- 差异能力集中在这六点：**卡级归属（含精确/推断分级）**、**NVSentinel 健康条件直接呈现**、**排队归因**、**多集群视角下的同一套口径**、**FinOps 浪费洞察（僵尸占卡与多卡单用）**、**跨层因果诊断与修复计划闭环**。

## 不做什么

明确列出，避免期待错位：

- 不提供 GPU 历史利用率曲线（交给 Prometheus/DCGM 与监控页；FinOps 只给窗口结论，不给曲线）。
- 不做 MIG 分区管理、不做 vGPU 切分（交给 GPU Operator、HAMi）。
- 不执行驱逐、cordon、GPU reset（交给 NVSentinel；诊断建议的 cordon 也只是生成待审批的变更计划）。
- 不直接修改任何集群状态：页面上能触发的写路径只有「生成修复计划」，执行永远发生在[变更计划](./change-plans)审批通过之后。