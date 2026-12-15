# GPU 与加速卡

给 KubeOsprey 加一页加速卡视图：按卡看哪个 Pod 在用、节点为什么被摘掉、排队任务卡在哪一步。

## 这页回答什么

- **卡级归属**：不是「节点有几张卡」，而是具体到卡号与容器。优先用 device plugin 写进容器的 GPU UUID（`NVIDIA_VISIBLE_DEVICES` / `AMD_VISIBLE_DEVICES`）精确绑定；Pod 只声明数量时按序推断，并在界面上标成「推断」。
- **节点健康**：直接读 NVIDIA NVSentinel、node-problem-detector 写进 Node Conditions 的结论，红色表示该条件当前是故障，灰色表示当前正常。
- **排队归因**：把调度器的 `PodScheduled=False` 消息归成「卡不够 / Taint 不匹配 / 选择器不匹配 / 节点不可调度」，并保留调度器原话。

只读，不分配卡、不切分、不驱逐、不重置。

## 依赖的后端

插件是纯前端，数据来自 KubeOsprey 内置的 GPU 接口（同仓库 `pkg/gpu`）：

| 接口 | 用途 |
| --- | --- |
| `GET /api/v1/gpu/overview` | 汇总：卡总数、已分配、空闲、排队数 |
| `GET /api/v1/gpu/nodes` | 节点与卡级视图、健康条件、Taint |
| `GET /api/v1/gpu/queue` | 排队 Pod 与调度器原因 |

接口走 `apiClient`，自动携带登录态与当前集群（`x-cluster-name`）。宿主如果没有这三个接口，页面会显示接口错误，不会伪造数据。

## 安装

```sh
pnpm install
pnpm run build
pnpm run pack
```

把生成的 `kube-osprey-gpu-0.1.0.tar.gz` 从 **插件管理 → 从文件安装** 上传，启用后侧边栏「应用」分组出现「GPU 与加速卡」。

开发时用 `pnpm run dev`，把输出的地址配到 KubeOsprey 的 `PLUGIN_DEV_URL`，改代码刷新页面即可。

## 与内置页面的关系

同一份能力在主仓里也有一份内置页面（`/gpu`，`ui/src/pages/gpu-page.tsx`）。插件面向「不想升级主仓、只想加一页」的场景；两者读同一套接口，口径一致。

## 不做的事

- 不装 device plugin、不碰 GPU Operator
- 不做 MIG 分区、vGPU 切分
- 不执行 cordon、drain、GPU reset
- 不画历史利用率曲线（那是 DCGM + Prometheus 的活）