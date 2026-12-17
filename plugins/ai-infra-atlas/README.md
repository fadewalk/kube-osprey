# AI Infra 地图（AI Infra Atlas 联动）

把 [AI Infra Atlas](https://fadewalk.github.io/ai-infra-atlas/) 的 7 层 69 个组件映射到当前集群：已经装了什么、还缺什么、每一层去哪里学。

## 这页回答什么

- **全栈索引**：按 L1 算力、L2 调度、L3 训练、L4 推理、L5 存储、L6 网络、L7 观测与 GitOps 浏览 Atlas 组件。
- **现场检测**：通过 CRD、Deployment/DaemonSet/StatefulSet、节点资源/标签、CSIDriver 与 Prometheus 集成，判断当前集群是否检测到组件，并给出证据。
- **落地建议**：汇总尚未检测到的「常问」组件，每个组件都带 Atlas 专题、交互课程与 AI-Fundamentals 手册入口。
- **诚实边界**：没有可靠识别规则的组件标成「需确认」，「未检测到」不会伪装成「没有安装」。

只读，不安装、不修改、不删除任何集群资源，也不在运行时访问外部网站。

## 依赖的后端

插件是纯前端，数据来自 KubeOsprey 内置接口（同仓库 `pkg/atlas`）：

| 接口 | 用途 |
| --- | --- |
| `GET /api/v1/ai-infra/stack` | 当前集群的 7 层组件检测结果、摘要与建议 |

接口通过 `apiClient` 自动携带登录态与当前集群。宿主如果没有该接口，页面会显示加载失败，不会伪造数据。

## 安装

```sh
pnpm install
pnpm run build
pnpm run pack
```

把生成的 `kube-osprey-ai-infra-atlas-0.1.0.tar.gz` 从 **插件管理 → 从文件安装** 上传，启用后侧边栏「应用」分组出现「AI Infra 地图」。

## 与内置页面的关系

主仓也内置了同一份页面（`/ai-infra`，`ui/src/pages/ai-infra-page.tsx`）。插件面向「不升级主仓、只加一页」的场景，两者读同一套接口，口径一致；内置页额外提供搜索与状态筛选。

## 不做的事

- 不安装 GPU Operator、Kueue、vLLM、Argo CD 等任何组件
- 不替代 Atlas 专题、课程与手册，只提供跳转入口
- 不做调度、GPU 切分、故障自愈或 GPU 成本核算
- 不读取全部 Pod，不扫描容器进程；检测是轻量启发式而非全量运行时审计