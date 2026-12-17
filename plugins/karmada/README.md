# Karmada 视图

给 KubeOsprey 加一页 Karmada 控制面只读视图：成员集群健康状态、资源分发绑定，以及下发给成员集群的 Work 状态。

## 这页回答什么

- **成员集群**：每个 Karmada `Cluster` 的 Ready 条件、原因与说明、同步模式（Push / Pull）、Kubernetes 版本、节点就绪数与 Taint。
- **资源分发**：每个 `ResourceBinding` / `ClusterResourceBinding` 把哪个资源模板分发到了哪些成员集群，以及每个集群是否已应用、整体的待调度 / 应用中 / 已应用 / 失败状态。
- **Work 对象**：控制面生成的 Work、来源 ResourceBinding、清单数量以及 Applied / Available 条件。

只读视图：不创建、不修改 `ResourceBinding`、`Work` 或 `Cluster` 对象，也不参与调度、分发、驱逐与故障转移。

## 依赖的后端

插件是纯前端，数据来自 KubeOsprey 内置的 Karmada 接口（同仓库 `pkg/karmada`）：

| 接口 | 用途 |
| --- | --- |
| `GET /api/v1/karmada/overview` | 汇总、成员集群、ResourceBinding / ClusterResourceBinding、Work |

接口走 `apiClient`，自动携带登录态与当前集群（`x-cluster-name`）。请选择运行 Karmada 控制面的集群。集群里没有 Karmada CRD 时页面会显示「未检测到 Karmada」，不会报错。

## 安装

```sh
pnpm install
pnpm run build
pnpm run pack
```

把生成的 `kube-osprey-karmada-0.1.0.tar.gz` 从 **插件管理 → 从文件安装** 上传，启用后侧边栏「应用」分组出现「Karmada 视图」。

开发时用 `pnpm run dev`，把输出的地址配到 KubeOsprey 的 `PLUGIN_DEV_URL`，改代码刷新页面即可。

## 与内置页面的关系

同一份能力在主仓里也有一份内置页面（`/karmada`，`ui/src/pages/karmada-page.tsx`）。插件面向「不想升级主仓、只想加一页」的场景；两者读同一套接口，口径一致。

## 不做的事

- 不创建或修改 PropagationPolicy、OverridePolicy、ResourceBinding
- 不触发调度、副本重均衡、集群驱逐或故障转移
- 不替代 Karmada 控制面与 karmadactl