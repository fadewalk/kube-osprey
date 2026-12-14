# 快速上手

这一页带你从「装好」走到「能用」：初始化账号、接入第一个集群、认一遍主界面，然后开始干活。安装方式见 [安装指南](./installation)。

## 第一步：初始化管理员

首次访问 `http://<你的地址>:8080` 会自动跳到 `/setup`，这里做两件事：

1. 创建管理员账号（用户名 + 密码），这个账号拥有全部权限
2. 连接第一个集群，可以填 kubeconfig，也可以先跳过，登录后再加

::: tip
如果这个实例交给别人用，建议初始化完成后立刻在「设置 → 用户管理」里给同事分配账号，而不是共用管理员。
:::

## 第二步：连接集群

「集群管理」页右上角「新建集群」有三种接法：

| 方式 | 适用场景 | 需要什么 |
| --- | --- | --- |
| 直连（kubeconfig） | 集群 API Server 对 KubeOsprey 可达 | 一份能用的 kubeconfig |
| 导入 | 一次性接入多个集群 | 合并后的 kubeconfig 文件 |
| Cluster Agent | 集群在内网、API Server 不可直连 | 在目标集群里 apply 一份清单 |

直连方式把 kubeconfig 整段粘进去，起个名字即可，凭据会加密后存在数据库里。集群列表里能看到连接状态和版本，点进去可以改描述、配 Prometheus 和 AlertManager 地址。

::: warning
kubeconfig 里如果写的是 `127.0.0.1` 或容器内地址，KubeOsprey 是连不上的——它跑在容器里，那个地址指的是容器自己。改成集群对外可达的地址。
:::

## 第三步：认识主界面

左侧栏按用途分组：

- **Overview / Multi-Cluster**：单集群概览和多集群汇总
- **Applications**：Helm Release、PromQL Explorer、告警中心、日志中心、健康诊断、变更单、拓扑、应用目录
- **Workloads**：Pods、Deployments、StatefulSets、DaemonSets、Jobs、CronJobs、ReplicaSets、镜像版本
- **Networking**：Service、Ingress、Gateway API 资源

顶部有三样东西值得记住：

- **集群切换器**：所有工作负载页面都跟着当前集群走
- **全局搜索（⌘K / Ctrl+K）**：直接搜资源名、类型、命名空间，不用一层层点进去
- **命令面板**：新建、导入、刷新等操作都在里面

## 每天会用到的几件事

**看 Pod 为什么挂了**：Pod 列表点进详情，看事件、条件时间线、容器状态，右侧能直接开日志和终端。

**改 YAML**：任何资源详情页都能编辑 YAML，保存走 merge patch，不会因为 `resourceVersion` 冲突把你弹回去重来。

**批量操作**：工作负载列表勾选多个对象，可以批量扩缩容、批量换镜像、批量重启，执行前会生成变更单让你确认。

**查历史**：资源详情页的「历史」标签能看到这个对象过去的变化记录，改坏了可以对照。

**多集群对比**：Multi-Cluster 页把所有集群的节点、Pod、健康分放一起看，适合值班时扫一眼。

## 下一步

- [监控](./monitoring)：接 Prometheus，看 CPU/内存/网络的趋势和 PVC 用量
- [日志中心](./log-center)：跨 Pod 聚合查日志
- [变更单](./change-plans)：让危险操作走审批
- [RBAC 配置](../config/rbac-config)：给不同人分权限
- [安全加固](../config/security-hardening)：上生产前必读