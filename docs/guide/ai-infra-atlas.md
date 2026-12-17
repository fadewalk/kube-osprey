# AI Infra 落地地图

KubeOsprey 的定位是**轻量、云原生、AI 原生**的 Kubernetes 工作台。AI Infra 落地地图把 [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) 的 7 层 69 个组件知识图谱，和当前集群里真实安装的组件对上号：

- 已经有什么：从 CRD、工作负载、节点资源与 Prometheus 集成里找运行时证据；
- 还缺什么：按 Atlas 的常问组件与分层给出待评估清单；
- 为什么重要：每个组件都带着 Atlas 的定位说明、专题、课程与手册入口。

它是一张**只读落地地图**，不是安装器、不是调度器、也不是新的控制面。KubeOsprey 不替你装 GPU Operator、Kueue、vLLM 或 Argo CD，只负责把「地图」和「现场」对齐。

![AI Infra 落地地图](/screenshots/ai-infra.png)

## 快速开始

进入侧边栏 **AI Infra 地图**（路径 `/ai-infra`）。不需要额外安装任何组件，只要有当前集群的访问权限就能看到：

- 检测出的组件与证据（例如 `Deployment gpu-operator/gpu-operator · 1/1 ready`）；
- 未检测到的组件与人工确认提示；
- 每个组件跳转到 Atlas 专题、交互课程与 AI-Fundamentals 手册的链接。

如果侧边栏配置是旧版本，按界面提示更新侧边栏，或直接访问 `/ai-infra`。

::: tip 插件版
不想升级主仓二进制时，可以安装同仓库的 `plugins/ai-infra-atlas` 插件（`AI Infra 地图`）。插件复用同一套后端接口，检测口径一致；可从 GitHub Release 附件下载 `kube-osprey-ai-infra-atlas-0.1.0.tar.gz`。
:::

## 页面怎么读

### 顶部四个数

| 指标 | 含义 |
| --- | --- |
| 已检测组件 | 当前集群中找到运行时证据的组件数 / Atlas 组件总数（69） |
| 重点组件覆盖 | Atlas 标出的 39 个「常问」组件中，当前集群已检测到的数量 |
| 覆盖分层 | 7 层中有至少 1 个组件被检测到的层数 |
| GPU 资源 | 节点上报的 GPU 资源总数与 GPU 节点数 |

### 分层与筛选

页面按 Atlas 的七层组织：

1. **L1 算力与设备**：GPU 怎么被发现、切开、分配；
2. **L2 队列与调度**：Kueue、Volcano、KAI、Koordinator 等；
3. **L3 训练编排**：Kubeflow Trainer、JobSet、KubeRay、Argo Workflows 等；
4. **L4 推理服务**：vLLM、SGLang、KServe、Gateway API Inference Extension、llm-d 等；
5. **L5 数据与存储**：Fluid、JuiceFS、3FS、MinIO、Ceph 等；
6. **L6 高速网络**：Multus、SR-IOV、RDMA、Cilium 等；
7. **L7 平台与观测 + GitOps**：Prometheus、Grafana、DCGM Exporter、Argo CD、Flux、Karmada 等。

点击分层卡片只看该层，或选「全部」按层浏览；支持按组件名、组织、描述搜索，以及按状态和「常问」筛选。

### 组件状态

组件卡片上的状态只有三种，避免把「不知道」说成「没有」：

| 状态 | 含义 | 怎么处理 |
| --- | --- | --- |
| 已检测 | 找到了明确的运行时证据 | 展开「检测依据」核对命名空间、工作负载与就绪副本 |
| 未检测到 | 扫描正常完成，但没有匹配到该组件的特征 | 如果确认没有部署，按需从 Atlas 专题评估；如果用了其他部署方式，以集群实际配置为准 |
| 需确认 | 没有可靠的自动识别规则，或读取资源时部分失败 | 看卡片里的人工确认提示，或点专题链接核对 |

已检测的工作负载如果存在副本未就绪，会额外标记「副本未就绪」。

### 下一步可补齐的能力

页面会把每层尚未检测到的「常问」组件汇总成建议清单，并链接到对应 Atlas 专题。它是**评估入口**，不是强制安装清单：例如只做推理的集群不需要为了凑覆盖度安装训练编排组件。

## 检测是怎么做的

一次扫描只读取以下集群信息，复杂度与集群工作负载数量线性相关，不遍历 Pod：

| 数据源 | 用途 |
| --- | --- |
| CRD 名称与 API Group | 识别 Kueue、Volcano、Kubeflow、KServe、Argo CD、Flux、Karmada 等 Operator/CRD 型组件 |
| Deployment / DaemonSet / StatefulSet 的名称、命名空间与镜像 | 识别 GPU Operator、DCGM Exporter、vLLM、SGLang、Prometheus、Grafana 等 |
| 节点 `status.allocatable` 资源与标签 | 识别 `nvidia.com/gpu`、`amd.com/gpu`、昇腾资源、MIG 标签、RDMA 资源等 |
| `CSIDriver` 对象 | 判断集群是否存在 CSI 驱动 |
| KubeOsprey 已配置的 Prometheus | 作为 Prometheus 已接入的证据 |

### 边界与已知限制

- **不是全量运行时扫描**：为了在 1000 节点集群上保持轻量，不读取全部 Pod，也不读取容器进程或 GPU 硬件状态。某个组件如果只以裸 Pod 或静态 Pod 方式运行，可能识别不到。
- **启发式识别会有误判/漏判**：规则基于工作负载名、镜像名、CRD 和节点标签，同一组件可能有多种部署方式（例如外部托管的 Prometheus、非标准命名空间的 vLLM）。因此「未检测到」不等同于「没装」，「需确认」会明确标出需要人工核对的组件。
- **读取失败会显式降级**：CRD、工作负载或节点读取失败时，响应里的 `partial` 为 `true`，并附带 `notes`；此时未匹配的组件会返回 `need check`（`unknown`），不会误报为「未检测到」。
- **只读且不访问外网**：检测只调用集群 API 与本机已配置的 Prometheus 数据源；Atlas 目录内嵌在二进制里，运行时不会请求 Atlas 网站。卡片上的跳转链接只在你点击时打开浏览器。

## 推荐怎么用它做落地评估

不用一次装齐 69 个组件。按「能不能跑满卡、能不能稳定产出 Token」倒推：

1. **先看 L1**：如果节点有 GPU 资源但没有 GPU Operator / Device Plugin / DCGM Exporter，先补齐设备发现与指标采集；
2. **再看 L2**：卡少人多、训练任务成组提交时，评估 Kueue、Volcano 或 KAI，先解决配额与排队可见性；
3. **按业务选 L3 或 L4**：训练集群看 Kubeflow Trainer / JobSet / KubeRay；推理集群看 vLLM / SGLang、KServe 或 Gateway API Inference Extension；
4. **最后补齐 L7 与 L6**：Prometheus、Grafana、DCGM、Argo CD / Flux 决定你能不能看见故障、回滚变更；多机多卡训练再深入 L6 的 RDMA / Multus / SR-IOV；
5. **L5 按数据链路选**：对象存储、缓存与模型仓库按现有环境接入，不为了「覆盖地图」重复建设。

每一步都从 Atlas 专题里的选型表与生产坑开始，用落地地图确认现场，不要反过来用地图凑组件。

## 与现有页面的分工

| 页面 | 回答的问题 | 与落地地图的关系 |
| --- | --- | --- |
| GPU 与加速卡（`/gpu`） | 哪张卡归哪个 Pod、GPU 节点健康状况、排队卡在哪 | L1 / L2 的深水区；落地地图给出全栈位置与缺失项 |
| Karmada 只读视图（`/karmada`） | 多集群控制面与分发状态 | L7 多集群治理；落地地图只做安装检测 |
| AI Infra 地图（`/ai-infra`） | 7 层 AI 基础设施装了什么、还缺什么、去哪里学 | 全栈索引与落地评估入口 |

## HTTP API

两个接口都需要登录态，鉴权与其它集群接口一致：

```bash
# 内嵌的 Atlas 目录（不访问集群）
curl -s -b cookie.txt https://kube-osprey.example.com/api/v1/ai-infra/catalog

# 当前集群的落地检测
curl -s -b cookie.txt -H "x-cluster-name: prod" \
  https://kube-osprey.example.com/api/v1/ai-infra/stack
```

`/api/v1/ai-infra/stack` 返回摘要（节选）：

```json
{
  "catalogVersion": "2026-12-17",
  "atlasUrl": "https://fadewalk.github.io/ai-infra-atlas/",
  "cluster": "prod",
  "partial": false,
  "summary": {
    "total": 69,
    "detected": 8,
    "notFound": 41,
    "unknown": 20,
    "hotTotal": 39,
    "hotDetected": 6,
    "layersCovered": 4,
    "gpuNodes": 16,
    "nodes": 120,
    "workloads": 420,
    "crds": 85,
    "gpuResources": 128
  },
  "layers": [
    {
      "id": "L1",
      "name": "算力与设备",
      "total": 10,
      "detected": 3,
      "hotTotal": 8,
      "hotDetected": 2,
      "components": [
        {
          "id": "gpu-operator",
          "name": "NVIDIA GPU Operator",
          "status": "detected",
          "health": "healthy",
          "evidence": [
            { "kind": "Deployment", "namespace": "gpu-operator", "name": "gpu-operator", "detail": "1/1 ready" }
          ]
        }
      ]
    }
  ],
  "recommendations": [
    {
      "layer": "L1",
      "layerName": "算力与设备",
      "title": "L1 算力与设备：5 个重点组件尚未检测到",
      "detail": "按 Atlas 专题评估是否需要落地：DCGM Exporter、MIG 硬件切分、……",
      "componentIds": ["dcgm", "mig"],
      "topicUrl": "https://fadewalk.github.io/ai-infra-atlas/gpu.html"
    }
  ]
}
```

完整字段以实际接口返回为准。

## 目录同步

内嵌目录快照位于 `pkg/atlas/catalog.json`，来源于 [ai-infra-atlas](https://github.com/fadewalk/ai-infra-atlas) 首页的 `window.ATLAS_DATA`。Atlas 更新后，在仓库根目录运行：

```bash
node scripts/sync-ai-infra-atlas.mjs ../ai-infra-atlas/index.html
```

然后重新构建 KubeOsprey，并确认 `pkg/atlas/detect_test.go` 通过。检测规则在 `pkg/atlas/detect.go`，新增可自动识别的组件时同步补充规则与测试。

## 插件

插件源码在 `plugins/ai-infra-atlas`，复用 `GET /api/v1/ai-infra/stack`：

```bash
cd plugins/ai-infra-atlas
pnpm install
pnpm run build
pnpm run pack
```

把生成的或从 Release 附件下载的 `kube-osprey-ai-infra-atlas-0.1.0.tar.gz` 从 **插件管理 → 从文件安装** 上传即可。插件是纯前端模块，需要宿主已包含 `/api/v1/ai-infra/stack` 接口。

## 相关阅读

- [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/)：从 GPU 到 Token 的生态地图
- [GPU 与加速卡](./gpu.md)
- [Karmada 只读视图](./karmada.md)
- [KubeOsprey 与 Kite 的差异](./differences.md)