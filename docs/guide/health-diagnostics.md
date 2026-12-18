# 健康诊断

健康诊断对集群运行一组内置检查，把结果汇总为一个健康评分和可操作的风险项列表，回答"这个集群现在健康吗"，而不需要自己手写查询。

![健康诊断](/screenshots/health-diagnostics.png)

## 报告内容

- **健康评分**：由检查结果推导出的 0–100 总分。
- **风险项**：按四个类别分组，每项带严重级别（`critical`、`warning`、`info`）、发生次数与样例：
  - `nodes` — NotReady 节点、资源压力等节点层问题。
  - `workloads` — 异常或频繁重启的 Pod、OOMKilled 容器（`pod_oom_killed`，critical）、无可用 Endpoints 的 Service（`service_no_endpoints`）、就绪副本低于期望的工作负载（`workload_degraded`）。
  - `storage` — PVC 绑定与容量问题。
  - `platform` — 控制面与平台组件健康。
- **控制面组件**：API Server、Scheduler、Controller Manager、etcd 的 ready/total 状态。
- **资源消耗 Top 榜**：CPU 与内存用量最高的节点和 Pod。该部分仅在集群启用 [Prometheus](../config/prometheus-setup) 时展示。

## 多集群总览

总览页把你可访问的全部集群放在一屏，除了节点 / Pod / 命名空间 / Service 的规模数字，还给每个集群一个 **Ready 健康条件**：

| 状态 | Reason | 含义 |
| ---- | ------ | ---- |
| Ready（True） | `ClusterReady` | 全部节点就绪 |
| Ready（False，降级） | `NodesNotReady` / `NoNodes` | 有节点未就绪，或集群没有注册节点 |
| Ready（False，不可达） | `ClusterUnreachable` / `ClusterAgentWaiting` / `ListFailed` | API Server 探测失败、Cluster Agent 尚未连接，或读取资源失败 |

- 每次刷新都会直接请求一次 API Server 的 `/version` 做探测，而不是只读 informer 缓存，避免集群挂掉后仍显示旧数据。
- 条件带有 `lastTransitionTime`，页面显示“已持续 X 分钟/小时/天”，故障集群排在最前，顶部有就绪 / 降级 / 不可达计数。
- 连接失败或 Cluster Agent 尚未连上的集群也会出现在列表里，不再从总览消失。

### 跨集群工作负载分布

总览页底部按 `namespace/name` 聚合各集群的 Deployment / StatefulSet / DaemonSet，显示每个集群的“就绪/期望”副本数：

- 绿色 = 已就绪，黄色 = 部分就绪，红色 = 0 就绪；未完全就绪的工作负载排在最前。
- 点击某个集群标签会切换到该集群并打开对应工作负载详情。
- 只做只读聚合，不含跨集群调度或迁移能力。

## 一键排障

风险项列表中的每个检查项都提供快捷动作：

- **AI 排查**：把该检查项的类别、严重级别与样例作为上下文，直接在 AI 助手中发起一次根因分析——助手会关联相关事件与日志并给出修复建议，权限仍遵循当前用户的 RBAC。
- **查看日志**：当检查项样例能定位到具体 Pod 时，跳转到日志中心并预置命名空间与 Pod 过滤条件；无法定位到 Pod 的检查项（如部分节点层问题）不显示该入口。

## API

| 方法  | 路径                            | 用途                       |
| ----- | ------------------------------- | -------------------------- |
| `GET` | `/api/v1/health-report`         | 单集群健康报告             |
| `GET` | `/api/v1/clusters/overview`     | 多集群健康条件与规模聚合   |
| `GET` | `/api/v1/clusters/workloads`    | 跨集群工作负载副本聚合     |

::: tip
健康检查在每次请求时实时计算、不落库——页面加载看到的就是集群当前状态。
:::
