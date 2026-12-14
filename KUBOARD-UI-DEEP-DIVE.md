# Kuboard 前端交互深挖（真机观察版）

> 观察对象：本地容器 `kuboard/kuboard:v4`（v4.3.7.3），地址 http://localhost:8888，账号 admin / Kuboard123。
> 观察方式：真实登录后逐页读取可访问性树（AX）与 DOM 文本；容器内的浏览器视口不可用，本轮以结构/文案/控件状态为证据，截图待补。
> 目的：只提炼交互范式与信息架构，在 KubeOsprey 里原创实现，不复刻皮肤/代码。

## 1. 参考环境事实

| 项 | 值 |
| --- | --- |
| 运行时 | Colima（vz），Docker 29.5.2 |
| 数据库 | 容器 `kref-db`，MariaDB 11.3.2，库 `kuboard`，账号 `kuboard/Kuboard123` |
| Kuboard | 容器 `kuboard-ui`，端口 `8888→80`、`10081` |
| 启动脚本 | `~/.kuboard-ref/up.sh`（docker create/run 在沙箱内会挂起，改由终端执行） |
| 登录 | `/login?to=/home/index`，成功后 `/home/index` |

## 2. 信息架构（左侧导航，全部可折叠）

```
首页
Agent 变更审批
集群管理        ├ Kubernetes 集群  ├ 节点  ├ 名称空间
工作负载
服务与网络
配置与存储
集群 RBAC
定制资源定义
应用管理
运维与可观测
系统管理
```

要点：

- **一级分组 + 二级资源**，分组标题默认折叠，展开后直接列出资源入口；「集群管理」是唯一默认展开候选。
- **独立一级入口**给「Agent 变更审批」「定制资源定义」——把"变更管控"和"CRD"当成一等公民，而不是塞进设置里。
- 侧栏底部无版本号，版本号放在**登录页**（`v4.3.7.3` 可点，跳 changelog）。

## 3. 顶栏（登录后）

从左到右：`展开菜单`、`全局搜索 (Ctrl K)`、`语言`、`主题设置`、`消息通知（2 条）`、用户菜单（首字「系」）。

交互细节：

1. **全局搜索常驻并标注快捷键**，按钮文案直接写 `全局搜索 (Ctrl K)`，不是只放一个放大镜。
2. **消息通知带未读数徽标**（2），点开是下拉面板，不是跳新页面。
3. **主题设置独立按钮**（不是塞进用户菜单），登录页也有 `系统 / white / dark` 三态单选。
4. 用户菜单用**首字圆形头像**，没有花哨头像上传。

## 4. 首页（/home/index）

- 首屏是「集群概览」，空态文案明确："暂无可访问的集群 / 当前账号没有任何集群的访问权限。请联系管理员为你分配集群或命名空间权限。"
  - 空态**告诉用户下一步找谁**，而不是只写"暂无数据"。
- 底部是**页签式工作台**：`K8S事件 (0)` / `待办 (2)`，待办里是**可执行提醒**：
  - "您的密码将在 2026-12-18 过期。" → `修改密码`
  - "从未执行过配置备份，建议立即导出一次配置快照。" → `去备份` / `知道了`
  - 即：提醒 = 文案 + 主行动 + 忽略，三件套齐全。

## 5. 登录页（/login）

控件顺序：版本链接、主题三态（系统/white/dark，默认系统）、语言下拉、`UIMCP/OpenAPI` 图标入口、品牌区（Kuboard + "Kubernetes 多集群管理"）、表单（用户名、密码、`重置`、`登录`）、页脚官网链接。

值得抄的点：**重置按钮与登录并列**（不是只留一个主按钮）；**主题在登录前就可选**；**OpenAPI/MCP 入口前置到登录页**，明示"这产品对外有 API"。

## 6. 集群列表（/cluster/clusters）

- 顶部筛选条：`编号` 输入 + `重置` + `展开`（**渐进披露**：默认只给一个最常用条件，展开才出高级条件）。
- 主行动：`导入集群`（右上，主色按钮）。
- 表格列：编号 / 集群名称 / 描述 / 集群版本 / 导入状态 / 集群状态 / 创建时间 / 操作；**每个可排序列头带独立"按 X 排序"按钮**。
- 空态：大图形 + "暂无数据" + 底部 `共 0 条`。
- 分页：`10条/页`、上一页/下一页、`第 1 页`、`前往 [1] 页`。

## 7. 导入集群（/cluster/clusters/create）——最值得对标的一张表单

顶部先给**一段解释性横幅**："将 Kubernetes 集群导入到 Kuboard 之后，并不影响 Kubernetes 集群的独立性……即使 Kuboard 不可用，集群仍然可以正常工作。" 先消除顾虑，再让用户填。

字段与交互（按出现顺序）：

1. `集群名称`（必填，星号在 label 前）
2. `集群描述`（多行）
3. `所在时区`：下拉，选中后在右侧**同时显示 `UTC+08:00 上海` 与 `Asia/Shanghai`**
4. `NodePort 端口范围`：占位提示"如 30000-32767，留空使用默认"，旁边**常驻显示默认值 `30000-32767`**
5. `导入方式`：`kubeconfig 文件导入`（默认）/ `Secret Token 导入` 单选
6. `kubeconfig`：代码编辑器 + `跟随界面主题`开关（默认开）+ `编辑器主题`下拉（`（浅色）base16-light`）
7. 编辑器下方**说明块**：告诉用户去哪拿 `/etc/kubernetes/admin.conf`、支持哪些安装工具
8. `context`（必填）：下拉，**未粘贴 kubeconfig 时显示"请先在上面的代码区粘贴…"并禁用**
9. `apiServer`（必填）：从 kubeconfig 解析后可编辑
10. `跳过主机名校验`：开关，**默认开**
11. `proxyUrl`：占位解释"如果 Kuboard 所在服务器需要通过代理服务才能访问到 apiServer…"

范式总结：

- **必填项用星号 + 置灰/禁用联动**，不靠提交后报错。
- **默认值直接可见**（时区、NodePort 范围、开关状态），减少"我不知道该填什么"。
- **代码编辑器跟随主题**，并给编辑器主题单独下拉——重表单也要照顾观感。
- **前置解释 + 字段级帮助文本**，把运维顾虑写在表单里。

## 8. 与 KubeOsprey 的差距（本轮新增，按优先级）

| # | Kuboard 有 | KubeOsprey 现状 | 建议 |
| --- | --- | --- | --- |
| 1 | 顶栏全局搜索 + `Ctrl K` 标注 | 未常驻 | 顶栏加搜索入口，绑定 `Ctrl/Cmd+K`，先做资源名/命名空间跳转 |
| 2 | 消息通知未读徽标 + 下拉面板 | 无 | 复用现有告警/事件接口做通知中心 |
| 3 | 待办工作台（密码过期/备份提醒 + 主行动 + 知道了） | 无 | 首页底部加"待办"页签，先接 2 条真实提醒 |
| 4 | 集群列表渐进筛选（展开高级条件） | 单层筛选 | 筛选条加"展开"，高级条件折叠 |
| 5 | 列头独立排序按钮 | 部分 | 表格组件统一加排序按钮与 `aria-sort` |
| 6 | 导入集群向导（解释横幅 + 分步/分区 + 编辑器主题） | 表单分区已有，缺解释横幅与默认值展示 | 在 `cluster-dialog` 顶部加说明块，NodePort/时区显示默认值 |
| 7 | context 未就绪时禁用并提示 | 无 | kubeconfig 解析前禁用 context/apiServer |
| 8 | Agent 变更审批一级入口 | 无 | 放到"运维"分组，先做只读审批列表 |
| 9 | 应用管理 / 运维与可观测 / 集群 RBAC / CRD 一级分组 | 部分缺失 | 侧栏补组，空态可先上 |

## 9. 下一步落地顺序（不改后端优先）

1. 顶栏：全局搜索（Ctrl K）+ 通知中心壳子（读现有事件 API）。
2. 集群列表：展开式高级筛选 + 列头排序按钮。
3. 导入集群表单：解释横幅、默认值并排显示、context 禁用联动。
4. 首页：待办页签（密码/备份/证书三类提醒，先本地规则）。
5. 侧栏：补「应用管理」「运维与可观测」「集群 RBAC」「定制资源定义」分组与空态。

## 10. 补充观察（本轮已实测）

### 用户管理（/auth/users）

- 顶部「来源」下拉（默认 `内建用户库`）——**用户是"多来源"模型**，内建库只是其一。
- 筛选：`编号` + `重置` + `展开`；旁边独立开关 `仅看不可用`（默认开）。
- 表格：行多选（`选择所有行`）、**可展开行**（`展开当前行`）、列 `来源/编号/用户名/姓名/邮箱/用户状态/MFA/创建时间/操作`。
- 编号是链接（`00000000001`），点进去是详情；`admin` 状态用 `已启用` 胶囊，MFA 空值显示 `-`。
- 菜单结构：`用户与权限 → 用户 / 用户组 / 角色`，三层。

### 名称空间（/k8s/api/namespaces）

- 标题右侧固定 `官方文档` / `API 参考` 两个外链。
- 范围控件：`多范围 / 单范围` 单选 + `筛选`（折叠）+ 左侧 `集群` 树（带 `输入关键字进行过滤`）。
- 工具条：`导出 CSV` + `自动刷新` 下拉。
- 表格：`名称/集群/状态/标签/创建时间/操作`，行多选。
- 空态可操作："当前范围内没有 namespaces / 当前集群 / 名称空间筛选条件下没有资源。可以切换范围，或先创建对象。" 计数用 `已加载 0 条`。
- 名称空间下还有 `限制范围 / 资源配额 / 服务账户` 三个子页。

### 工作负载（/k8s/apps/deployments）

- 列表页顶部有 `本列表的数据来自 Kuboard 本地缓存` 徽标按钮——**数据来源可见**，点开可刷新缓存。
- 同样的 `多范围/单范围`、`筛选`、集群树、`导出 CSV`、`自动刷新`。
- 表格：`名称/集群/名称空间/就绪/创建时间/操作`。
- 工作负载子菜单：`部署 / 有状态副本集 / 自动伸缩 / 守护进程集 / 任务 / 定时任务 / 容器组`——**Kuboard 本身没有 ReplicaSets 一级入口**，此前 G3 的判断需要修正，不必为此加侧栏项。

### 落地记录（本轮已改代码）

- `ui/src/components/settings/cluster-dialog.tsx`：在集群表单顶部加入**导入说明横幅**（"注册集群不改变它的运行方式，KubeOsprey 离线时工作负载照常运行；凭据只保存在服务端"），对应 Kuboard 导入页的解释性文案范式；`tsc --noEmit` 通过。

> 复刻边界：不复制 Kuboard 的 CSS/图标/皮肤与源码；以上均为通用交互范式，用 KubeOsprey 自己的设计令牌实现。


## 11. 复核与落地（第二轮）

复核结论：§8 的 9 项里，多数在 KubeOsprey 里**已经有对应实现**，之前只写在文档里没核对代码，属于误判；本轮把真正缺的补齐。

| # | 能力 | 复核结果 | 本轮动作 |
| --- | --- | --- | --- |
| 1 | 全局搜索 Ctrl/Cmd+K | 已有（`global-search-provider.tsx`，顶栏 `search.tsx` 带 ⌘K） | 无需改 |
| 2 | 通知中心 + 未读徽标 | 缺 | 新增 `components/notification-menu.tsx`，顶栏铃铛 + 计数徽标 + 下拉 |
| 3 | 待办工作台 | 已有（`components/overview-todos.tsx`：密码过期/待审批/告警） | 无需改 |
| 4 | 集群列表渐进筛选 | 缺 | `cluster-management.tsx` 加搜索框 + 状态分段筛选 + `展开筛选`（连接方式）+ 重置 + 空结果态 |
| 5 | 列头排序按钮 | 缺 | `action-table.tsx` 支持 `meta.sortable`，列头出排序按钮与 `aria-sort`；集群名/版本已标记 |
| 6 | 导入表单说明与默认值 | 部分 | 上一轮加说明横幅；本轮 `cluster-import-dialog.tsx` 加 kubeconfig 实时解析预览（context 数量、context 名、apiServer），解析失败禁用导入 |
| 7 | context 未就绪禁用 | 缺 | 由解析预览承担：无 context / YAML 非法直接禁用提交并给错误 |
| 8 | Agent 变更审批一级入口 | 已有（`/change-plans` + `ChangePlanBadge`） | 无需改 |
| 9 | 侧栏补组（应用管理/运维/RBAC/CRD） | 已有（`sidebar-config-defaults.ts` 分组 + 嵌套子组） | 无需改 |

新增文案：`notificationCenter.*`、`clusterManagement.filter.*`、`clusterManagement.dialog.detectedContexts|parseError`（zh/en 均已补）。

验证：`tsc --noEmit`、`eslint`、`vitest` 70 项（新增 3 条排序用例）、`pnpm --dir ui run build` 全部通过，`static/` 已重建。


## 12. 第三轮收口（列表与表单全量对齐）

| 项 | 落地内容 | 代码 |
| --- | --- | --- |
| 导出 CSV | 工具栏「导出 CSV」导出当前筛选结果；批量操作里也可只导出选中行；UTF-8 BOM、逗号/引号转义、嵌套字段点号展开 | `lib/csv-export.ts`、`resource-table.tsx`、`resource-table-toolbar.tsx` |
| 自动刷新 | 复核已有：工具栏 `refreshInterval` 下拉 + `刷新` 按钮 + Pod 的 watch 开关 | `resource-table-toolbar.tsx` |
| 多范围 | 复核已有：命名空间选择器支持多选（逗号列表），等价 Kuboard 的多范围/单范围 | `selector/namespace-selector.tsx` |
| 数据来源提示 | 用 watch 连接点 + 刷新控件替代 Kuboard 的「本地缓存」徽标 | `resource-table-toolbar.tsx` |
| 导入向导 | 改为两步：1 提供 kubeconfig（文件/粘贴 + 即时校验）→ 2 复核 context 列表与 apiServer 后导入；非法 YAML 无法进入下一步 | `settings/cluster-import-dialog.tsx` |
| 用户 MFA 列 | 用户表新增 MFA 状态列（读后端 `mfa_enabled`），来源列复核已有 `provider` | `settings/user-management.tsx`、`types/api.ts` |
| 二级页 | 复核已有：`用户/用户组/角色` 在设置页签，`限制范围/资源配额/服务账户` 走资源目录页 | `settings-sections.tsx`、`resource-catalog.ts` |

**有意保留的差异**：Kuboard 的行内展开用「展开当前行」；KubeOsprey 用详情页 + 编辑/权限弹窗承载同等信息，不再重复做行内折叠，避免两套详情入口。

验证：`tsc --noEmit`、`eslint`、`vitest` 78 项（CSV 4 条 + kubeconfig 解析 4 条）全过，`static/` 已重建（本地 8080 直接可看）。


## 13. 系统设置页对照（Kuboard /config/systemconfigs）

实际观察到的页签：`JWT Token / 集群缓存设置 / 日志参数设置 / 用户登录设置 / 审计策略设置 / 界面设置 / 节点 Shell / MCP Server / 配置备份 / 节点分池 / 菜单项设置`；系统管理下另有 `系统设置 / 授权文件 / 平台健康诊断 / 配置备份`。

| Kuboard | KubeOsprey | 结论 |
| --- | --- | --- |
| JWT Token / 用户登录 / 审计策略 / 日志参数 | 设置页 general/oauth/audit 等页签 | 已有对应 |
| 界面设置 + 菜单项设置 | 主题切换 + 侧栏配置（`sidebar-config-context`） | 已有 |
| 节点 Shell | 浮动 Kubectl 终端（`FloatingTerminal`） | 已有 |
| MCP Server | 后端 `pkg/mcpserver` + 审计 | 已有 |
| 配置备份 | 本轮新增「配置备份」页签：导出集群/用户/角色 JSON 快照（不含密钥） | 部分对齐：提供导出，恢复仍需人工 |
| 平台健康诊断 | `/diagnostics` 健康诊断页 | 已有 |
| JWT Token 直接编辑 / 授权文件 / 节点分池 | 已补齐，但换了形态：签名密钥（只给指纹 + 轮换）、本地授权文件、基于节点标签的分池 | 见 §15：功能位不留空，不复刻明文私钥的做法 |

落地：`settings/config-backup.tsx`，注册进 `settings-sections.tsx`（`backup` 页签），中英文案已补。

最终验证：`tsc --noEmit` 0 错；`eslint` 仅保留既有 fast-refresh 提示；`vitest` 78 项全过；`pnpm --dir ui run build` 通过，`static/` 已重建。

## 14. 第四轮：把菜单树逐个走完，剩下能借鉴的就两处

本轮先做的事是把 Kuboard 的侧栏结构完整抓下来（DOM 直接读，不再逐个点击），拿到的是全量菜单树，而不是前几轮那样一个页面一个页面猜。

**完整菜单树（实测）**

- 首页 / Agent 变更审批
- 集群管理：Kubernetes 集群、节点；下挂名称空间子组（名称空间、限制范围、资源配额、服务账户）
- 工作负载：部署、有状态副本集、自动伸缩、守护进程集、任务、定时任务、容器组
- 服务与网络：服务与路由子组（服务、路由、Ingress 类）、网关子组（网关类、网关、HTTP 路由、TLS 路由、TCP 路由、UDP 路由、gRPC 路由、跨命名空间引用授权）、网络策略
- 配置与存储：配置中心子组（配置字典、密文）、存储子组（存储类、存储卷、存储卷声明）
- 集群 RBAC：角色、角色绑定、集群角色、集群角色绑定
- 定制资源定义
- 应用管理：Helm Release 子组（Release 列表、市场浏览）、常用操作子组（调整镜像版本、导入 K8S 对象、导出 K8S 对象）
- 运维与可观测：资源全景图、事件、操作审计、审计策略
- 系统管理：用户与权限子组（用户、用户组、角色）、设置子组（系统设置、授权文件、平台健康诊断、配置备份）

对着这棵树逐项核对 KubeOsprey，结论是**只剩两处是真缺口**，其余都已有对应实现。前几轮已经踩过一次「没核代码就说缺」的坑，这次每一条都先 Grep 再下判断。

### 14.1 缺口一：Gateway API 只有一半

Kuboard 的网关子组列了 8 个资源，KubeOsprey 之前只有 4 个（Gateway / HTTPRoute / GRPCRoute / ReferenceGrant），缺 GatewayClass、TLSRoute、TCPRoute、UDPRoute。缺的这几个恰好是做四层代理和多协议网关时最先要看的对象。

已补齐：`resource-catalog.ts` 新增 4 个资源定义（GatewayClass 为集群级），`types/api.ts` 的 `ResourcesTypeMap` / `ResourceTypeMap` 同步登记，网关子组改为列出全部 8 项。

顺带改掉一个遗留问题：子组里的条目之前带着 `defaultHidden`，折叠展开后仍然看不到；现在进入子组的条目统一置为可见，靠父级折叠来控制噪音，而不是两层隐藏叠加。

### 14.2 缺口二：没有跨类型的工作负载镜像视图

Kuboard 的「应用管理 → 调整镜像版本」是一个任务导向的入口：先选集群、类型（只支持 Deployment / StatefulSet / DaemonSet）、名称空间，然后在一张表里改镜像，表头是「N 个工作负载待调整」，右下角一个「执行变更」。

KubeOsprey 之前只有单资源列表页里的批量改镜像，改 Deployment 要去 Deployment 页、改 StatefulSet 要去 StatefulSet 页。基础镜像整体升级这种场景，恰恰是三类工作负载都要动的。

已新增 `/workload-images`（侧栏「工作负载」组末尾）：

- 类型 chip 多选，默认三类全开；命名空间选择器 + 关键字搜索（匹配工作负载、名称空间、容器、镜像）
- 一张表按「容器」粒度展开，列：类型 / 名称 / 名称空间 / 副本数 / 容器 / 当前镜像 / 目标镜像
- 目标镜像是行内输入框，改动行整行高亮，顶部实时显示「N 项待变更」，主按钮同步为「执行变更（N）」
- 额外加了一个 Kuboard 没有的小工具「按标签批量替换」：填原标签和新标签，把当前筛选结果里标签命中的行一次性填好草稿，再人工确认后提交。用于 `v1.24.3 → v1.25.0` 这种整体升级，比逐行粘贴稳。
- 提交是逐条串行调用 `updateWorkloadImage`，单条失败不中断，最后汇总成功数与首条失败原因

刻意没照抄的：Kuboard 的执行变更是一次性提交整批（失败即整批回滚语义不明），KubeOsprey 选择逐条提交 + 明细回报，出问题时知道具体是哪一行没成。

### 14.3 其余菜单项的对照结论

| Kuboard | KubeOsprey | 结论 |
| --- | --- | --- |
| 工作负载 7 类 | 部署/有状态副本集/守护进程集/任务/定时任务/容器组/自动伸缩 | 已对齐 |
| 服务与路由子组 3 项 | Ingress / Service / NetworkPolicy，且已做成同名子组 | 已对齐 |
| 网关子组 8 项 | 本轮补齐 8 项 | 本轮补齐 |
| 配置中心 + 存储子组 | ConfigMap / Secret / StorageClass / PV / PVC | 已对齐 |
| 集群 RBAC 4 项 | Role / RoleBinding / ClusterRole / ClusterRoleBinding | 已对齐 |
| 定制资源定义 | `/crds` + `/crds/:crd` | 已对齐 |
| Helm Release 列表 / 市场浏览 | `/charts` + Artifact Hub 搜索 | 已对齐 |
| 调整镜像版本 | 本轮新增 `/workload-images` | 本轮补齐 |
| 导入 / 导出 K8S 对象 | 创建对话框支持 YAML、`exportResourcesAsYaml` 支持批量导出 | 已对齐，入口分散在列表页 |
| 资源全景图 | `/topology` | 已对齐（Kuboard 的这张图本地没集群可看，无法逐点比对） |
| 事件 / 操作审计 / 审计策略 | `/events`、设置里的审计日志与审计策略 | 已对齐 |
| 用户 / 用户组 / 角色 | 设置页签 | 已对齐 |
| 系统设置 11 个页签 | 见 §13 | 见 §13 |
| 授权文件 / 节点分池 / JWT 明文编辑 | 均已实现（§15） | 第五轮补齐 |

### 14.4 验证

`tsc --noEmit` 0 错；`eslint` 改动文件无告警；`vitest` 25 个文件 87 项全过——新增镜像引用解析 6 条（带 registry 端口的 tag、无 tag、digest 后缀、repo 与 tag 往返）和新页面渲染 3 条（三类工作负载按容器摊平、目标镜像改动前提交按钮禁用、空态分支）；`pnpm --dir ui run build` 通过，`static/` 已重建。

### 14.5 一句话回答「还有没有可借鉴的」

有，但只剩边角：网关资源补齐了，任务导向的运维入口补了一个。再往下挖，能抄的就不是交互而是商业版功能（授权、节点分池），这部分按 §13 的结论不做。继续在 Kuboard 上加页面的边际收益已经很低——它的信息架构现在和 KubeOsprey 基本一一对应。

## 15. 第五轮：把「不复刻」三项全部补上

上一轮留了三处「有意不做」：JWT 明文可编辑、授权文件、节点分池。这一轮全部补齐，但每一处都换成了对 KubeOsprey 更合适的形态——**功能位不留空，做法不复刻**。

### 15.1 签名密钥（替代 JWT 明文编辑）

Kuboard 把 `authTimeSalt / jwtTokenPublicKey / jwtTokenPrivateKey` 三个文本框直接摊在页面上，私钥明文可改。这在多副本部署下会直接导致各实例签发互不认可的 Token，而且私钥一旦被页面回显就等于泄漏。

KubeOsprey 的等价能力做成 `/settings → 签名密钥`：

- 只展示 `HS256`、密钥指纹（SHA-256 前 16 位）、密钥长度、来源（数据库 / 环境变量 / 自动生成）、凭证有效期，**密钥本身永不出服务端**
- 提供「轮换密钥」：必须手输 `ROTATE` 才能点，轮换后所有会话立即失效（含当前会话），已签发的 API Token 不受影响
- 若实例通过 `JWT_SECRET` 环境变量注入密钥，页面会显示「由环境变量管理」并禁用轮换——因为 `ensureJWTSecret` 每次读设置都会把环境变量值写回，控制台改了也会被覆盖，与其做个假按钮不如说清楚

实现要点：

- `OAuthManager` 的 `jwtSecret` 加了 `sync.RWMutex`，读写统一走 `signingKey()`，`SetJWTSecret()` 支持运行时换钥（原来是无锁的裸字段拷贝，轮换必然出竞态）
- `model.SaveJWTSecret()` 落库 `general_setting.jwt_secret` 并同步 `common.JwtSecret`
- 新增 `model.JWTSecretSource()` 判断密钥来源

### 15.2 节点分池

Kuboard 的「节点分池」是商业版能力，作用是给节点分组后让工作负载按池调度。

KubeOsprey 用**节点标签**实现，不引入 CRD：标签键 `kite.io/node-pool`，工作负载直接写 `nodeSelector` 即可生效，不需要装任何额外组件。

`/settings → 节点分池`：

- 按池聚合展示：节点数/就绪数、CPU 与内存总容量、Pod 上限、kubelet 版本集合
- 每个节点显示就绪状态、角色、是否被 cordon
- 未打标签的节点归到「未分池节点」，单独卡片且不可删除——这块恰恰最该被看见，因为所有没写 nodeSelector 的工作负载都可能落到它们上面
- 新建池：名称实时校验（小写字母/数字/连字符、≤63、重名、保留字），节点多选列表里直接标出每个节点当前所属池
- 删除池：只清标签，不动节点

后端 `pkg/nodepools`：`GET /api/v1/node-pools`、`GET /node-pools/nodes`、`POST /node-pools`、`PATCH /node-pools/:name`、`DELETE /node-pools/:name`，挂在 `defaultAPI` 组上继承集群中间件，并加 `RequireAdmin`。

### 15.3 授权文件

Kuboard 的「授权文件」是导入商业许可。

KubeOsprey 做成**本地授权文件**，明确不做联网激活、不做密码学防篡改：文件是 JSON（或 Base64 的 JSON），必填 `licensee`、`expiresAt`（RFC3339），可选 `maxNodes`、`features`、`issuedAt`。页面提供状态卡（社区版/已授权/即将到期/已过期 + 剩余天数 + 功能清单 + 文件指纹）与导入/移除。

这条有意保持诚实：这是自托管产品，没有签发 CA 就没有可验证的签名链，所以文档与界面都写「本地校验，不做联网激活」，不去伪造一个看起来像商业授权的验签流程。

后端 `pkg/system/license.go` + `model.License`（已进 AutoMigrate）：`GET/PUT/DELETE /api/v1/admin/license`。

### 15.4 顺带修掉的语言包缺口

新增的语言一致性测试（中英键集合必须完全相等）第一次跑就抓出 **45 个只在中文里存在的键**——`rbac.title`、`userManagement.*`、`apikeyManagement.*`、`templateManagement.*`、`log.jumpToBottom` 等。英文界面此前会回退成中文或直接显示键名。已全部补齐。同时补了英文缺失的 `settings.tabs.apikeys`。

这个测试留在仓库里，以后改文案漏一边会直接失败，而不是等用户看到。

### 15.5 验证

- 后端：`go build ./...`、`go vet ./...` 无错；`go test ./...` 全过（新增 `pkg/nodepools` 5 组用例、`pkg/system/license_test.go` 5 组用例）
- 路由实测：临时实例（`DB_DSN=/tmp/kite-verify.db PORT=8099`）启动后 `/healthz` 200，`/api/v1/admin/license/`、`/api/v1/admin/auth-token/`、`/api/v1/node-pools/` 均返回 **401 而非 404**，确认已注册且受保护
- 前端：`tsc --noEmit` 0 错、`eslint` 无新增告警、`vitest` **26 文件 90 项全过**（新增语言包一致性 3 条）、`pnpm --dir ui run build` 通过，`static/` 已重建

至此 Kuboard 菜单树上的每一项都有对应实现，§14.3 表格里最后一行「不复刻」已失效。
