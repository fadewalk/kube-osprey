# GPU 与加速卡

GPU 页回答三个问题，而且只回答这三个：

1. **哪张卡现在归哪个 Pod** —— 不是「这个节点有几张卡」，而是具体到卡号与容器。
2. **这台机器为什么不能用** —— 把 NVIDIA NVSentinel、node-problem-detector 写进 Node Conditions 的结论原样呈现，不重新发明健康判定。
3. **排队的 GPU 任务卡在哪一步** —— 直接取调度器给出的原因，归类成四种可操作的结论。

它是一层**只读观察面**：不分配卡、不切分卡、不驱逐 Pod、不重置 GPU。这些事已经有专门的组件在做，重复造一遍只会比它们做得差。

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

三个接口都在集群维度，鉴权与其它集群接口一致（登录态 + 当前集群请求头 `X-Cluster-Name`）。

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

## 以插件方式安装

这一页同时以**插件包**的形式提供，位于仓库 `plugins/gpu/`。适合"不想升级主仓、只想加一页"的场景：

```bash
cd plugins/gpu
pnpm install
pnpm run build   # 类型检查 + 构建
pnpm run pack    # 产出 kube-osprey-gpu-<version>.tar.gz
```

在 KubeOsprey 的 **插件管理 → 从文件安装** 上传该包，启用后侧边栏「应用」分组出现「GPU 与加速卡」。插件是纯前端，读的仍是上面三个 `/api/v1/gpu/*` 接口，所以**后端必须是本仓库的版本**；宿主没有这些接口时页面会直接报错，不会伪造数据。

装了插件后，侧边栏会同时存在内置的「算力资源」与插件的「GPU 与加速卡」，两者数据完全一致。只想留一个的话，在侧边栏设置里把另一项设为隐藏即可。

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


## 与上游 Kite 的差异

- Kite 上游没有 GPU 相关代码，也没有对应页面；社区曾有卡级视图的 PR 提案，最终以「建议做成插件」关闭，未合并。
- KubeOsprey 把它做成**内置模块**而非可安装插件，原因很直接：卡级归属需要后端聚合 Node、Pod、Condition、Taint 四类数据，而 Kite 的插件机制只允许纯前端代码、不能注册后端 API。
- 差异能力集中在这四点：**卡级归属（含精确/推断分级）**、**NVSentinel 健康条件直接呈现**、**排队归因**、**多集群视角下的同一套口径**。

## 不做什么

明确列出，避免期待错位：

- 不提供 GPU 历史利用率曲线（交给 Prometheus/DCGM 与监控页）。
- 不做 MIG 分区管理、不做 vGPU 切分（交给 GPU Operator、HAMi）。
- 不执行驱逐、cordon、GPU reset（交给 NVSentinel）。
- 不在页面上修改任何集群状态：这一页的所有按钮只有「刷新」。