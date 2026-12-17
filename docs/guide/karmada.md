# Karmada 只读视图

KubeOsprey 可以读取当前集群里的 Karmada 控制面对象，在一个页面里查看成员集群健康、资源分发结果与 Work 状态。它**只读**：不参与 Karmada 的调度、分发与故障转移，和 Karmada 控制面是互补关系。

## 前置条件

- 选择运行 Karmada 控制面的集群（宿主集群，存在 `cluster.karmada.io` 与 `work.karmada.io` CRD）。
- 当前集群凭证需要能 list 以下资源：`cluster.karmada.io` 的 `clusters`，以及 `work.karmada.io` 的 `resourcebindings`、`clusterresourcebindings`、`works`。
- 集群没有安装 Karmada 时会显示「未检测到 Karmada」和原因说明，不会返回错误。

## 页面内容

### 成员集群

读取每个 Karmada `Cluster` 对象：

- **Ready 条件**：`True` / `False` / `Unknown`，以及 `reason`、`message` 和最近变更时间；异常集群排在前面。
- **基础信息**：同步模式（Push / Pull）、Kubernetes 版本、节点总数与就绪数（`status.nodeSummary`）、存活时长。
- **Taint**：`spec.taints` 列表，包含 key、value 与 effect。

### 资源分发

汇总 `ResourceBinding`（命名空间级）与 `ClusterResourceBinding`（集群级）：

- 资源模板的 `apiVersion` / `kind` / `name` / `namespace`。
- 目标集群列表，以及每个集群的 `applied` 状态与 `appliedMessage`。
- 整体状态：**待调度**（`Scheduled=False`）、**应用失败**（`FullyApplied=False` 且 reason 含 fail）、**应用中**、**已应用**。
- 支持按资源、命名空间、集群筛选；最多展示前 200 条，超出时给出提示。

### Work 对象

列出 `work.karmada.io` 的 `Work`：

- 命名空间、名称、存活时长。
- 来源 `ResourceBinding`（来自 `resourcebinding.karmada.io/name`、`resourcebinding.karmada.io/namespace` 标签）。
- 清单数量（`spec.manifests`）。
- `Applied` / `Available` 条件与失败说明。
- 最多展示前 200 条，超出时给出提示。

## 接口

| 接口 | 说明 |
| --- | --- |
| `GET /api/v1/karmada/overview` | 返回 `{available, version, summary, clusters, bindings, works, notes}`，按当前集群查询，沿用集群访问权限检查 |

没有安装 Karmada 时返回 HTTP 200、`available: false` 以及 `notes` 说明。

## 插件

页面同时以纯前端插件形式提供，位于仓库 `plugins/karmada/`：

```sh
cd plugins/karmada
pnpm install
pnpm run build
pnpm run pack   # 产出 kube-osprey-karmada-0.1.0.tar.gz
```

从 **插件管理 → 从文件安装** 上传并启用后，侧边栏「应用」分组会出现「Karmada 视图」。插件调用同一套 `/api/v1/karmada/overview` 接口，因此后端需要包含该接口的版本（v0.19.4 及以上）。

## 边界

- 不创建、修改、删除任何 Karmada 对象，不改动 `ResourceBinding`、`Work` 或 `Cluster`。
- 不触发调度、副本重均衡、集群驱逐与故障转移。
- 不提供 `PropagationPolicy` / `OverridePolicy` 的策略编辑，只读视图聚焦控制面的实际结果。