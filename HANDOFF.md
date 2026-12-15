# KubeOsprey 项目交接文档

> 更新时间：2026-10-29（**2026-10-29 完整去除 kite 标识，与上游彻底分叉**：Go module `github.com/fadewalk/kube-osprey`、环境变量 `KUBE_OSPREY_*`（旧 `KITE_*` 仍可读但打弃用告警）、chart `charts/kube-osprey`（OCI 路径随之改为 `ghcr.io/fadewalk/charts/kube-osprey`，**首个新 tag 发布前该路径不存在**）、API Key 前缀 `kubeosprey<id>-`（旧 `kite<id>-` 继续接受）、注解域 `kube-osprey.io/*`。SDK/外部契约保留：`@kite-dev/plugin-sdk`、宿主名 `kite`、`kite_plugin_*`、`kite-plugin-*` i18n 命名空间、`requires.kite`（双键读取）、`plugins.kitehq.dev`、e2e 的 `charts.kitehq.dev` 夹具。原 2026-10-15/17 的品牌层策略（保留代码标识以合并上游）已由用户决策废止。）（2026-10-15 品牌更名：项目品牌由 Kite 更名为 **Osprey**；2026-10-17 加 `kube-` 前缀统一为 **KubeOsprey**——展示名 `KubeOsprey`（UI/i18n/README/MFA issuer/Helm 描述），slug `kube-osprey`（仓库 `fadewalk/kube-osprey`、二进制名、`ui/package.json`）。品牌层仅覆盖 README/UI 文案/构建产物名，代码层标识（Go module `github.com/fadewalk/kube-osprey`、`KUBE_OSPREY_*` 环境变量、`charts/kite`、Docker 镜像名 `kite`）保留原名以保证上游合并。文中提到的 "Kite" 多指上游项目或历史语境。）
> 当前分支：`dev`（2026-10-17 由 `feat/kubepi-value-mvp` 改名——该分支已从一次性特性分支转为常驻开发线：上游更新先合入 dev，验证后快进 main）
> 当前 HEAD：`ae56105 feat: add terminal clipboard menu, shortcuts, and auto-reconnect`（**已推送**；remote 布局：`origin` = fadewalk/kube-osprey（本仓库，2026-10-17 由 fadewalk/osprey 改名，旧地址自动重定向），`upstream` = kite-org/kite（上游，仅 fetch），推送用 `git push origin <branch>`，拉上游用 `git fetch upstream`）

本文档用于把当前 KubeOsprey / KubePi 能力吸收工作交接给下一位开发者或 AI Agent。除非用户明确要求，不要重做已经完成的工作，也不要把本地工具目录加入提交。

## 1. 项目定位和总体决策

Kite 的目标不是复制 KubePi，而是建设：

> 安全、可靠、支持 Cluster Agent 和 AI 辅助运维的多集群 Kubernetes 控制面。

KubePi 只作为产品能力和交互体验参考。不要复制 KubePi 的 Go/Vue/Angular/gotty 源码；KubePi 使用 GPLv3 及额外条款，当前实现坚持在 Kite 的 Gin/GORM/React/TypeScript 架构中重新实现。

当前明确的产品边界：

- Harbor/Nexus/Docker Registry 由外部镜像平台负责，Kite 只做可选的只读镜像引用、Tag/digest 查询和 imagePullSecret 辅助，不重做镜像仓库后台。
- 原始 PromQL 被视为集群级可观测性能力，不做脆弱的 namespace 字符串改写；多租户隔离应由 Prometheus/Thanos/Mimir 等指标架构或受限查询模型提供。
- Cluster Agent、kubectl Terminal、Node Terminal 属于高权限能力，优先做最小权限、Break-glass、Token 生命周期和审计。

## 2. 已完成提交

### 2026-10-29 全量去除 kite 标识（rebrand/drop-kite-identifiers 分支，未提交）

- **规模**：约 390 个文件 / 2000 处。Go module → `github.com/fadewalk/kube-osprey`（518 import），`KITE_*` → `KUBE_OSPREY_*`（`pkg/common.Getenv` 统一入口 + 旧名回退告警），chart `charts/kite` → `charts/kube-osprey`（helper 名、values、release.yaml 的 tgz 通配、validate-chart.sh），Dockerfile/Makefile/deploy-demo 镜像与二进制 → `kube-osprey`，agent 镜像默认值（common.go 与 general_setting.go 两处）→ `ghcr.io/fadewalk/kube-osprey:latest`。
- **兼容垫片**：`common.Getenv` 旧 `KITE_*` 回退（一次性告警）；`Authorization: kite<id>-` 旧 API Key 继续接受；`requires.kite` 插件清单键双读；kubectl 会话 Pod 清理时新旧标签各删一次；前端 favorites localStorage 一次性迁移。
- **文档**：安装命令改为新 OCI 路径并删掉 `fullnameOverride`（chart 改名后 release 名即 fullname）；API Key 文档更新格式 + 旧前缀说明；`/guide/kite-cluster-agent` → `/guide/cluster-agent`（旧路径留 meta-refresh 存根）；AGENTS.md 品牌策略段重写。
- **架构图**：`docs/diagrams/{zh,en}/kube-osprey-*.{type}.json` + `docs/public/diagrams/{zh,en}/kube-osprey-*.html`，archify showcase 全过。另：架构图本身是本轮新增的 docs 页面（中英文 Architecture 页 + DiagramFrame 组件），在本次 rename 之前完成。
- **验证**：`go build/vet/test ./...` 31 包全绿；ui tsc + vitest 67 用例全绿；`helm lint`/`helm template`/`validate-chart.sh` 通过；docs build 通过。遗留 flaky：`helmutil` 两个联网测试偶发超时（外部仓库，与本改动无关）。
- **注意**：分支上还有两批未提交改动——① 本条 rename；② 更早的 docs 交互架构图（`docs/diagrams/`、`docs/public/diagrams/`、Architecture 页、DiagramFrame）；③ 再早的用户自己的 resource-sync/mcp-server 文档 WIP。提交时请分开成三个 commit。

### 原 KubePi Value MVP

| Commit | 内容 |
| --- | --- |
| `dc7f229` | Pod 文件路径校验、上传文件名校验、文件列表错误语义修复 |
| `73247e1` | Helm Chart `.tgz` 导出 API 和详情页导出按钮 |
| `2d6d49c` | PromQL instant/range query 后端 API |
| `fb6eb22` | PromQL Explorer React 页面、路由、侧边栏和 i18n |

### 第一轮生产安全基线

| Commit | 内容 |
| --- | --- |
| `d7f2f3c` | 中英文生产安全基线文档和 VitePress 导航 |
| `a8f8a73` | 启动密钥预检、数据库初始化 fail-closed、`/readyz`、本地开发兼容开关 |
| `16f3718` | Helm 加密 Secret 随机生成/保留、DB 类型和 DSN 校验、SQLite `Recreate`、readiness 使用 `/readyz` |
| `eeda143` | WebSocket 默认同源校验，支持 `CORS_ALLOWED_ORIGINS` 显式 allowlist |
| `c2b3347` | 通用资源、CRD、Apply、AI、Helm 历史记录统一敏感字段脱敏 |
| `cbf11f7` | 新建 GeneralSetting 中 kubectl Terminal 默认关闭，前端回退值同步 |

### Docker、权限和 Break-glass

| Commit | 内容 |
| --- | --- |
| `5edd33b` | `.dockerignore`、固定 Dockerfile pnpm 版本 `10.33.0`，缩小构建上下文并提高可复现性 |
| `ecd8351` | Cluster Agent 权限档位 `readOnly` / `operator` / `admin` / `custom` |
| `b29d825` | Cluster Agent 权限档位 Manifest 单测和 API/UI 字段修正 |
| `ae49fc7` | kubectl Terminal 改为每会话临时 ServiceAccount/ClusterRoleBinding/Pod 并清理 |
| `4ca0290` | Break-glass 清理注释和格式收尾 |
| `55777e9` | 移除 `pkg/model` 未使用的 `initErr` 变量（golangci-lint 报错） |
| `1094770` | Cluster Dialog 仅格式化收尾 |
| `b7884d4` | kubectl Terminal 权限模式可配置：`kubectlPermissionMode`（`admin`/`operator`/`custom`，默认 `operator`）+ `kubectlClusterRole`；`operator` 模式每会话创建受限 ClusterRole（不含 Secrets/RBAC/节点写），`custom` 绑定已有 ClusterRole；会话结束清理临时 ClusterRole |
| `84b4d38` | 收紧 Cluster Agent operator 档位：补齐 pods/exec、attach、portforward，events/namespaces/nodes/PV/StorageClass/CRD/metrics 只读，Secrets 只读（Kite 控制台与 Helm Release 依赖），不授 RBAC/通配符；文档补充 roleRef 不可变、切换档位须先删 Binding |
| `94aa104` | Node Terminal 独立 break-glass：`nodeTerminalEnabled` 默认关闭，会话要求管理员角色 + 显式开启；bootstrap capabilities 增加 `nodeTerminalEnabled`，前端节点详情页按管理员+开关隐藏 Terminal tab；设置页增加独立开关和警告文案 |

## 3. 当前关键实现位置

### 启动、安全和健康检查

- `pkg/common/common.go`
  - `ValidateEncryptionKey`
  - `KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS`
  - WebSocket Origin 校验
- `app.go`
  - `initializeApp`
  - `appReady`
  - 数据库/GeneralSetting 失败时拒绝启动
- `routes.go`
  - `/healthz`：进程存活，保持兼容
  - `/readyz`：应用初始化完成后才返回 200
- `pkg/model/model.go`
  - `InitDB() error`
- `Makefile`
  - `make dev` 仅本地开发设置 `KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS=true`

生产环境不要设置 `KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS=true`。

### Helm 和 Docker

- `Dockerfile`
  - 固定安装 `pnpm@10.33.0`
- `.dockerignore`
  - 排除 `.codegraph`、`.zcode`、依赖目录、静态生成物、本地数据库等
- `charts/kite/templates/secret.yaml`
  - 新 Secret 随机生成 `KUBE_OSPREY_ENCRYPT_KEY`
  - `lookup` 保留已有 Secret 的加密密钥和 JWT
  - 非法 `db.type` / 缺少非 SQLite DSN 时模板失败
- `charts/kite/values.yaml`
  - `encryptKey` 默认空
  - SQLite 默认 `deploymentStrategy: Recreate`
  - readiness 默认 `/readyz`
- `scripts/validate-chart.sh`
  - 已修正 PostgreSQL 测试使用 `db.dsn`
- `docs/config/security-hardening.md`
- `docs/zh/config/security-hardening.md`

### Cluster Agent 权限档位

- `pkg/model/cluster.go`
  - `ClusterAgentPermission`
  - `ClusterAgentRole`
  - 常量：`readOnly`、`operator`、`admin`、`custom`
- `pkg/cluster/cluster_handler.go`
  - 创建 Cluster Agent 时校验权限档位
  - 新建 Agent 默认 `readOnly`
  - 旧数据库空值兼容为 `admin`
  - Manifest endpoint 根据 Token 读取权限档位
- `pkg/clusteragent/manager.go`
  - `RegistrationPermission`
- `pkg/clusteragent/manifest.go`
  - `GenerateManifestWithPermission`
  - `readOnly`：只读 ClusterRole
  - `operator`：限定常见工作负载、网络和批处理资源的读写
  - `admin`：兼容旧行为，绑定 `cluster-admin`
  - `custom`：绑定已有 ClusterRole，不创建同名 Role
- `ui/src/components/settings/cluster-dialog.tsx`
  - Cluster Agent 创建权限选择
- `pkg/clusteragent/manifest_test.go`
  - 权限档位 Manifest 覆盖

注意：operator 档位已于 2026-09-10 在 Colima k3s 用 `kubectl auth can-i --list` 实测验证（`84b4d38`）：工作负载读写 + 集群只读 + Secrets 只读，Secret/RBAC 写、节点写均确认拒绝。已知运维注意事项：Kubernetes 的 ClusterRoleBinding `roleRef` 不可变，切换档位必须先删除 `kite-cluster-agent` Binding 再应用新 Manifest（已写入安全基线文档中英文版）。后续如继续收紧，按实际页面 403 反馈补充资源，不要直接恢复 `cluster-admin`。

### Node Terminal Break-glass（基础门控已完成）

- `pkg/terminal/node_terminal_handler.go`
  - 会话要求：nodes exec RBAC + 管理员角色 + `nodeTerminalEnabled` 显式开启（默认关）
- `pkg/auth/bootstrap_handler.go`
  - capabilities 暴露 `nodeTerminalEnabled`
- `ui/src/pages/node-detail.tsx`
  - 非管理员或未开启时隐藏 Terminal tab
- `ui/src/components/settings/general-management.tsx`
  - 独立开关 + 特权 shell 警告文案（中英文）

Pod 本身仍是 `HostNetwork/HostPID/HostIPC + HostPath / + privileged`。剩余待做：节点范围限制、会话超时、审计日志，以及评估更小权限替代方案（见 P0-C 剩余项）。

### kubectl Terminal Break-glass（已完成权限模式可配置）

- `pkg/terminal/kubectl_terminal_handler.go`
  - 每次会话创建临时 ServiceAccount
  - `kubectlPermissionMode` 三档：
    - `admin`：绑定 `cluster-admin`，必须显式选择；
    - `operator`（默认）：每会话创建临时受限 ClusterRole `{session}-role`（工作负载读写 + 集群只读 + metrics 只读；不含 Secrets、RBAC、节点写）；
    - `custom`：绑定 `kubectlClusterRole` 指定的已有 ClusterRole（设置页强制非空）；
  - 会话结束或失败时清理 Pod、Binding、临时 ClusterRole、ServiceAccount
- `pkg/model/general_setting.go`
  - `KubectlPermissionMode` / `KubectlClusterRole` 字段与归一化（空值/非法值回退 `operator`）
- `pkg/settings/handler.go`
  - 设置 API 暴露/校验两个新字段
- `ui/src/components/settings/general-management.tsx`
  - 权限模式下拉、custom ClusterRole 输入、保存校验、i18n
- `pkg/terminal/terminal_handler_test.go`
  - 覆盖 operator/admin/custom 三档绑定、operator 角色不含 secrets、清理不删已有 custom ClusterRole

历史问题（旧 HEAD）"临时会话固定绑定 `cluster-admin`" 已由 `b7884d4` 解决。

### 历史脱敏

- `pkg/model/resource_history.go`
  - `RedactResourceYAML`
  - 脱敏 `password`、`token`、`secret`、`privateKey`、`clientSecret`、`kubeconfig`、`apiKey` 等字段
  - Kubernetes Secret 的 `data` 和 `stringData` 整体替换为 `[REDACTED]`
- 已接入：
  - `pkg/resources/generic_resource_handler.go`
  - `pkg/resources/cr_handler.go`
  - `pkg/resources/apply_handler.go`
  - `pkg/ai/tool_resource_execution.go`
  - `pkg/helmutil/history.go`
- 测试：`pkg/model/custom_type_test.go`

## 4. 本地验证环境和证据

### Colima

当前本机保留 Colima Kubernetes：

- Colima：`0.10.3`
- context：`colima`
- runtime：Docker
- Kubernetes：k3s `v1.35.0+k3s1`
- 节点：`colima`，状态 `Ready`
- Helm：`v4.2.4`
- kubectl：`v1.37.0`

查看状态：

```bash
colima status
kubectl config current-context
kubectl get nodes -o wide
helm list -A
```

### Helm 实际验证

已成功执行：

```bash
helm lint charts/kite
bash scripts/validate-chart.sh
```

已在 Colima 中完成：

- Helm 安装；
- SQLite + PVC；
- 用户创建和登录；
- Helm upgrade；
- 删除并重建 Pod；
- 数据和加密字段恢复；
- Helm rollback；
- `/healthz`、`/readyz`、`/api/v1/version`。

测试 namespace `kite-test` 和 `kite-persist` 已清理，Colima 集群保留。

### 当前已通过的代码检查

```bash
go test ./...
go vet ./...
pnpm --dir ui exec tsc --noEmit -p tsconfig.app.json
pnpm --dir docs exec vitepress build .
git diff --check
```

### Docker 构建

正式 Dockerfile 已成功构建：

```bash
docker build -t kite:dockerfile-test .
```

Linux arm64 临时构建也已成功，用于 Colima k3s：

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o /tmp/kite/kite .
```

## 5. 当前工作区状态

源码分支干净。以下本地目录已加入 `.gitignore`，**不要提交**：

```text
.codegraph/  .zcode/  /kuboard-reference/  /architecture-diagrams/  .playwright-mcp/
```

`kuboard-reference/` 是 Kuboard 逆向参考材料（clean-room 红线：只读对标语义，
不进仓库、不复制代码/UI/文案/API 路径）。本地开发库 `dev.db` 的 admin 密码
在 2026-10-10 被重置为 `KiteDev#2026`（bcrypt 直接写库，用户可在 UI 改回）。
另外注意：Kite 的角色变更会使已发 JWT 立即失效（上游行为），改完 RBAC 后需重新登录。

## 6. 下一阶段优先级

> 2026-10-10 更新：第 9 节的 Kuboard 三阶段与缺口分析 G1/G2/G3/G4/G9 均已交付
>（见第 10 节）。剩余为 G5/G6/G7/G8/G10 低优先级项与长期多集群观察，
> 详见 `KUBOARD-GAP-ANALYSIS.md`。

### P0：先完成高权限治理 ✅ A/B/C 基础项均已完成

#### A. 将 kubectl Break-glass 的 `cluster-admin` 改为可配置 ✅ 已完成（`b7884d4`）

已完成内容：

- GeneralSetting 新增 `kubectlPermissionMode`（`admin` / `operator` / `custom`，默认 `operator`）和 `kubectlClusterRole`；
- `admin` 必须显式选择，兼容旧 `cluster-admin` 行为；
- `operator` 每会话创建受限 ClusterRole，绑定临时 SA；
- `custom` 绑定已有 ClusterRole，设置保存时强制非空；
- kubectl Terminal 仍默认关闭；每会话仍创建临时 SA/Binding；会话结束清理全部临时对象（含临时 ClusterRole）。

#### B. 收紧 Cluster Agent operator 规则 ✅ 已完成（`84b4d38`）

- `operator` 档位已按 Kite 功能面重写并在 Colima k3s 用 `kubectl auth can-i --list` 实测：工作负载读写（pods 含 exec/attach/portforward、deployments/statefulsets/daemonsets/replicasets、jobs/cronjobs、svc/ep/configmap/pvc、ingress/netpol、PDB/HPA），只读（events/namespaces/nodes/PV/StorageClass/CRD/metrics/Secrets）；
- 明确排除：Secret 写、RBAC、节点写、通配符；
- 已在文档（中英文）记录 roleRef 不可变、切换档位先删 Binding 的注意事项。

后续如继续收紧：按实际页面 403 反馈补充资源，不要直接恢复 `cluster-admin`。

#### C. Node Terminal 单独 Break-glass ✅ 基础门控已完成（`94aa104`）

已完成：

- 独立 `nodeTerminalEnabled`，默认关闭；
- 会话要求 nodes exec RBAC + 管理员角色 + 显式开启；
- bootstrap capabilities + 前端 tab 隐藏 + 设置页开关与警告。

仍待做（后续批次）：

- 节点范围限制、会话超时、审计日志；
- 评估是否能用更小权限替代 privileged/root host shell（Pod 仍为 `HostNetwork/HostPID/HostIPC + HostPath / + privileged`）。

### P1：可靠性和供应链

1. ~~Cluster Agent Token 轮换、吊销和过期~~ **已交付（2026-11-11，dev/main `8788214`）**：`POST /api/v1/admin/clusters/:id/token/{rotate,revoke}`（managed-section 门 + 非 agent 集群 400）、`ClusterAgentTokenExpiresAt/RevokedAt` 模型字段（GORM 自迁移）、`resolveToken` 单点门禁过期/吊销（connect/register/manifest 三面同时生效）、rotate 可带 `expiresInSeconds` 并换发 manifest grant、rotate/revoke 均 `Disconnect()` 在线会话、集群列表暴露令牌状态、UI 集群行操作「轮换令牌/吊销令牌」（en/zh i18n 对齐）。验证：autoresearch 行为探针 14/14（含 1s TTL 过期、吊销后 rotate 恢复、非 agent 400），go test/vet、tsc、pre-commit 全绿。**已知跟进**：浏览器级 token 对话框走查因本机 colima 端口转发断裂未做（设置外壳要求已连接集群；两 profile 均 Running 但 API 端口 refused），colima 恢复后补。
2. Cluster Agent Manifest 镜像固定 digest；
3. kubectl/node/Agent 镜像固定版本，不使用 `latest`；
4. Passkey、Cluster Agent session 和 scheduler 的多副本共享存储；
5. 数据库备份、恢复和加密密钥轮换流程；
6. 将 `charts/**`、`deploy/**`、`scripts/**` 纳入 CI 路径触发；
7. CI 自动执行 Helm lint/template 和安全权限断言；
8. 增加 SBOM、镜像扫描和依赖漏洞检查。

### P1：已有能力产品化

1. PromQL Explorer 的 Metric/Label/Series 查询；
2. PromQL 图表、查询历史和模板；
3. 增加独立 `metrics.query` 权限；
4. Helm Release 与 Chart diff；
5. Helm Values 和 Rendered Manifest 导出；
6. Helm Auto Upgrade 的失败重试、变更审计和回滚预览；
7. Pod 文件大小限制、符号链接处理和操作审计。

### P2：选择性吸收 KubePi

只在明确产品需求下做：

- Grafana 只读 Dashboard 集成；
- SAML 2.0 企业身份兼容；
- 轻量 Harbor 镜像 Tag/digest 和 imagePullSecret 集成；
- Kubernetes 原生 RBAC 权限预览/委派。

不要做：

- Harbor 完整管理后台；
- KubePi Vue/Angular/gotty 迁移；
- AppMarket CRD；
- 原始 PromQL 的脆弱 namespace 字符串改写；
- 直接复制 KubePi GPL 源码。

## 7. 下一位 Agent 的启动步骤

1. 阅读本文件和 `AGENTS.md`。
2. 确认分支：

```bash
git status --short --branch
git log -8 --oneline --decorate
```

3. 保留 `.codegraph/`、`.zcode/` 为本地未跟踪目录。
4. 修改前先用 CodeGraph 或 Read 检查当前实现，不要假设历史文件仍未变化。
5. 每个安全改动独立提交，建议提交格式：

```text
fix: make kubectl terminal permission mode configurable
fix: tighten cluster agent operator permissions
fix: add node terminal break-glass controls
```

6. 每批至少运行：

```bash
gofmt -w <changed-go-files>
go test ./...
go vet ./...
pnpm --dir ui exec tsc --noEmit -p tsconfig.app.json
git diff --check
```

7. 涉及 Chart 时补跑：

```bash
helm lint charts/kite
bash scripts/validate-chart.sh
helm template kite charts/kite --namespace kite-system
```

8. 涉及真实集群权限时使用 Colima：

```bash
kubectl config use-context colima
kubectl get nodes
kubectl auth can-i --list --as=system:serviceaccount:<namespace>:<service-account>
```

9. 不修改或提交：

```text
static/
kite
bin/
node_modules/
.codegraph/
.zcode/
```

---

## 9. 下一阶段：吸收 Kuboard v4 能力（2026-10-09 新增）

完整实施计划见仓库根目录 **`KUBOARD-PARITY-PLAN.md`**，参考材料（Kuboard v4 行为逆向产物：
逆向报告、完整 OpenAPI 规格、MCP 工具契约）在 **`kuboard-reference/`**。

- Phase 1：内置 MCP Server（默认关，复用 API Key + RBAC + 审计）
- Phase 2：计划式审批（AI/MCP 写操作必须人审批，含 dry-run 与 before/after 快照）
- Phase 3：资源同步引擎（白名单模式，默认关）

注意 clean-room 红线：只对标语义，不复制 Kuboard 的代码、UI、文案或 API 路径命名。
开工前先读计划的"0. 背景与决策"和"1. 技术选型决策"两节。


## 10. Kuboard 吸收交付（2026-10-10 本轮）

上游 main（v0.16.0，含插件系统 #728）已合并进本分支（`e42ac1c`，冲突解法见提交）。
Kuboard 三阶段全部交付并真实集群（colima-xwssd k3s v1.35）验收通过。合并时工作区
曾出现文件损坏（NUL 字节 + 无关项目代码拼接），确认非有效工作后已 stash 并 drop。

### 提交清单

| Commit | 内容 |
| --- | --- |
| `e42ac1c` | 合并 origin/main（v0.16.0 插件系统等 15 提交），解决 4 处冲突 |
| `ac6282f` | 修复合并引入的 `/prometheus/query` 路由重复注册（gin 启动 panic），保留上游 QueryPrometheus 对（插件 SDK 契约） |
| `e7ccef3` | **P1 内置 MCP Server**：`pkg/mcpserver`（官方 go-sdk v1.3 Streamable HTTP，`POST/GET/DELETE /api/v1/mcp`），16 个只读工具，复用 API Key + RBAC（`ai.RunTool` 限定只读白名单），审计落 `mcp_audit_logs`，限流默认 60 次/分/用户，默认关闭 |
| `bf5b4c8` | **P2 计划式审批**：`pkg/changeplan` + 5 个 MCP 计划工具（create/append 即 dry-run/finalize CAS/status/apply 一次性 token），审批中心 `/change-plans`（Monaco diff、危险等级、侧边栏待审徽章），审批人≠创建人、apply 前逐步 RBAC 复查 |
| `d473ac7` | 顺序计划修复：delete 步骤目标由前序步骤创建时快照 NotFound 不再拒绝（降级 DRY_RUN_UNSUPPORTED） |
| `56803da` | **P3 资源同步引擎**：`pkg/syncengine` no-store reflector（手写分页 LIST + WATCH 续传 + 410 重建 + 退避），事件直接落 `sync_objects`/`sync_tasks`（内存零驻留），白名单默认关；泛型列表/详情/搜索优先走库、自动 fallback 直连；拓扑 API；集群连接预热 informer |
| `64f68c3` | 默认白名单补 replicasets/jobs（拓扑 owner 链曾断在第一层，浏览器实测发现） |
| `d5cae5a` | 聊天助手写路径接入审批（`aiChangePlanMode` 开关，kite-chat 计划审批即自动执行）；拓扑前端页 `/topology` |
| `0a74cf1` | `KUBOARD-GAP-ANALYSIS.md`（menu.yaml × OpenAPI × Kite 注册表深度对比，10 缺口排序）+ ReplicaSets 进工作负载侧边栏 |
| `6e2ea3b` | **G9** 同步引擎自观测（`/api/v1/admin/sync-engine/status` + restart-full-sync + 设置页面板）；**G4** 计划回滚（APPLIED → ROLLING_BACK → ROLLED_BACK，按快照逆序撤销，审批权限门槛） |
| `ec16e31` | **G1** Gateway API：sigs.k8s.io/gateway-api v1.3.0，gateways/httproutes/grpcroutes/referencegrants 注册进 scheme/registry/handlers/流量分组；NoMatch 泛型列表统一返回空（可选 CRD 缺失不再 500） |
| `dfd2905` | **G2** 快捷操作：`/api/v1/workload-ops/update-image` 与 `/restart`（deploy/sts/ds，非结构化对象 + update RBAC + 历史审计），Deployment/StatefulSet 详情页「编辑镜像」对话框 |

### 关键实现位置

- MCP：`pkg/mcpserver/{server,auth,tools,plan_tools}.go`；工具层复用 `pkg/ai`（`RunTool` 只读 / `ExecuteMutation` 写、`DryRunMutation`）
- 审批：`pkg/changeplan/{service,handler,chat_router,rollback}.go`，模型 `pkg/model/change_plan.go`
- 同步：`pkg/syncengine/{manager,reflector,store,status}.go`，模型 `pkg/model/sync.go`
- 快捷操作：`pkg/resources/workload_ops_handler.go`；前端 `ui/src/components/workload-image-dialog.tsx`、`ui/src/pages/{change-plans,topology}.tsx`

### 设计要点（不要回退）

- 计划审批三红线：apply 之外的路径不得写集群；approval_token 一次性消费；apply 前逐步 RBAC 复查。聊天计划（client=kite-chat）审批即自动执行（审批本身是闸门）
- 同步引擎 no-store：watch 事件直接落库，内存不驻留对象——几千 pod 规模下占用恒定，勿改回 informer 内存 Store
- 泛型列表 NoMatch 返回空列表是有意行为（可选 CRD 缺失的集群），不要改回 500

### 遗留（按 `KUBOARD-GAP-ANALYSIS.md` 优先级）

- G7 拓扑跨类关系边（service→pod selector、ingress→service，labels 已入库）
- G5 用户组管理 UI（后端已支持 group subject）、G6 审计策略、G10 Pod 调试容器注入（ephemeral containers）、G8 多集群聚合首页
- pods 的 `spec.nodeName` 内存索引仍在（节点页关联 pod 依赖），其内存卸载需先把该查询切到 sync 表
- 已知上游行为：角色变更会使已发 JWT 立即失效（改 RBAC 后被登出属预期，重新登录即可）

### 本地验证环境

`make dev` 起后端(8080)+vite(5173，若被占用顺延 5174)；登录 `admin` / `KiteDev#2026`
（dev.db 密码已重置）。真实集群 colima-xwssd 已导入；同步引擎/MCP 均可在
Settings → General 打开后按各卡片说明验证。

---

## 11. Kuboard 收尾与产品化补齐（2026-10-11 → 2026-10-13 本轮）

第 10 节之后的三轮工作：KubePolaris Tier1、Kuboard 走查加固、以及对标收官
（用户/授权/终端/导航全面补齐）。**本节取代第 10 节末尾的"遗留"清单**——
其中 G5（用户组）、G7（拓扑关系）、G10（调试容器，`pod_debug_handler.go`
早已实现）均已交付或确认存在；真正剩余的队列见本节末尾。

### 提交清单（按主题，旧 → 新）

KubePolaris Tier1 吸收：

| Commit | 内容 |
| --- | --- |
| `f7a825c` | AlertManager 告警中心（`/alerts`，静默管理，`pkg/alertmanager`） |
| `293741e` | 多 Pod 聚合日志中心（`/logs`，支持 `?namespace=&selector=` 深链） |
| `8f5d48c` | 集群健康诊断页（`/diagnostics`，健康评分） |

Kuboard v4.3 走查加固：

| Commit | 内容 |
| --- | --- |
| `5210221` | HTTP 操作审计日志（`operation_logs` + RequestID 中间件） |
| `692e2cc` | 概览页待办卡（审批/告警/密码过期）+ 集群健康卡 |
| `92c0e06` | 密码策略：长度/复杂度/有效期/历史密码，全入口校验，过期 403 |
| `23f9e7b` | Gateway API 补齐 TLS/TCP/UDPRoute（**新泛型资源须同时注册 registry + scheme**）+ 审计请求编号 + 日志中心深链 |
| `1acd57b` | Pod 列表行内日志直达（`?tab=logs`） |
| `446b230` | **G7** 拓扑 selector/config/storage 三类关系边（PVC 入白名单；Secret 引用生成占位节点，**不镜像内容**） |

对标收官（用户/授权/展示层）：

| Commit | 内容 |
| --- | --- |
| `20f3d16` | YAML 导出（详情下载 + 18 列表批量多文档导出）+ StatefulSet/DaemonSet/Job 行内日志入口 |
| `6b9cebf` | Pod 状态条件时间线卡（Scheduled/Initialized/ContainersReady/Ready + 通用回退） |
| `cc26521` | 事件存活/消亡过滤（30 分钟窗口，默认存活） |
| `d1db055` | 白标设置：站点标题 + Logo（bootstrap `branding` 块，登录页/侧边栏/页面标题消费） |
| `4dacdf9` | 修复：`bootstrap?.branding?.siteTitle` 必须可选链（旧后端无该块时白屏） |
| `02200fd` | 角色权限矩阵编辑器（简单/高级双模式）+ 用户「查看权限」合并视图 |
| `24cc6f5` | **本地用户组**：用户→用户组→角色链路，成员绑定可带失效日期 |
| `05d1228` | 侧边栏三级嵌套（网络→服务与路由/Gateway API）+ 中文侧边栏单行化（英文移到面包屑括号） |
| `e8653d4` | 修复子组重复 id（联动折叠 + 渲染错乱根因，见下） |
| `4016bd9`/`61fb950` | 命名空间分类仪表盘（`/namespaces/:name`）+ `?namespace=` 深链 |
| `6d2baf6` | Helm Release 历史逐版本 Values diff（与上一版对比，Monaco 左右分栏） |
| `256db1c` | 修复侧边栏版本号与 commit 链接（见下） |
| `ae56105` | 终端右键菜单/剪贴板快捷键/断线自动重连 + WS 回环来源豁免 |

### 关键实现位置

- 用户/授权：`pkg/model/user_group.go`、`pkg/users/group_handler.go`（路由 `/api/v1/admin/user-groups`）、`pkg/rbac/rbac.go`（`localGroupNamesForLocked` 并入角色解析）、前端 `ui/src/components/settings/user-group-management.tsx`、`permission-matrix.tsx`（共享矩阵/合并视图，`cellGranted` 镜像后端 `match()` 语义）、`user-permissions-dialog.tsx`
- 仪表盘/导出：`ui/src/pages/namespace-dashboard.tsx`、`ui/src/lib/yaml-export.ts`（ResourceTable `enableYamlExport` prop）
- 终端：`ui/src/components/terminal-content.tsx`（`attachCustomKeyEventHandler`、`sendStdinRef`、右键菜单、`autoRetryRef` 自动重连）
- 嵌套侧边栏：`ui/src/contexts/sidebar-config-defaults.ts`（`SIDEBAR_CONFIG_VERSION = 9`，`migrateSidebarItem` 递归保留 children）
- 白标：`pkg/model/general_setting.go`（siteTitle/siteLogo）、`pkg/auth/bootstrap_handler.go`（branding 块）

### 设计要点与坑（不要回退/不要再踩）

- **生成 item id 必须唯一**：子组父项无 url，曾从空串推导出相同 id → React key 冲突（行重叠错乱）+ 折叠状态共用（点一个另一个跟着动）；已改为 titleKey slug，迁移时对重复 id 加后缀
- **本地组权限继承不走 JWT**：组成员表进内存缓存（`loadRolesFromDB` 一并加载），`GetUserRoles` 把本地组名并入匹配集；成员/启停变更后调 `rbac.TriggerSync()`。实测：零直接角色的用户入组（绑 admin 角色）登录后可访问 admin API
- **cronjob 列表没有日志深链**：其 jobTemplate selector 在 Job 创建前为 nil，推不出来
- **角色模型是四元组笛卡尔积**（clusters×namespaces×resources×verbs，支持 `*`/`!`/正则）：一个角色表达不了"Pods 只读 + Deployments 读写"的逐格配对，矩阵编辑器只是真实可视化；含 `!` 或正则的角色打开时自动切高级模式
- **事件 TTL**：安静集群 Alive/Dead 两个过滤都是空属正常（事件早已过期），不是 bug
- **新泛型资源注册**：registry + `pkg/kube/client.go` scheme 两处都要（见 `23f9e7b`）；rbac 单测的 AutoMigrate 清单也要同步加新表
- **重建后端必须带 LDFLAGS**：裸 `go build -o kite .` 会把版本信息剥成 `vdev • unknown`。用 `make kite`；新 `scripts/get-repo-url.sh` 从当前分支跟踪的远程推导 commit 链接仓库（fork 克隆指向 fork）
- **WS 回环豁免**：`ValidateWebSocketOrigin` 放行 localhost/127.0.0.1/::1（任意端口）——Vite 代理 5174→8080 必需，生产同源不受影响
- **make 管道坑**：`make pre-commit 2>&1 | tail && git …` 会在 make 失败时继续执行 git（管道掩盖退出码）；且 cd 过 ui/ 后 make 找不到 target。pre-commit 单独在仓库根跑
- **语言存储键是 `i18nextLng`**（不是 `language`）；中文侧边栏已单行化，英文术语放面包屑括号（`glossed()` in dynamic-breadcrumb.tsx）——勿恢复两行样式
- **本地集群状态**：kubectl context `colima-xwssd` 是活集群（k3s v1.35）；默认 `colima` profile 曾死过，`colima start` 起的是另一个。UI 新会话默认选中死集群会报 "cluster not found"，切到 colima-xwssd 即可
- **dev 进程跨会话会丢**：vite 用 `cd ui && nohup pnpm exec vite --port 5174 --strictPort > /tmp/kite-vite.log 2>&1 &` 重启（5173 被旧进程 91147 占用）；后端 `make kite` 后 `pkill -f '^\./kite -v=5'` 再 `KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS=true nohup ./kite -v=5 &`
- **IAB/无头沙箱剪贴板**：`navigator.clipboard` 读写会被权限拒绝（代码路径相同，真实浏览器正常）；终端导出的 blob 下载在沙箱里看不到文件

### 剩余队列（均按需求触发，无阻塞）

> 2026-10-15 更新：上一会话遗留的「批量操作增强」已交付（`eb61ed7`：批量缩容 + 批量改镜像覆盖 Deployment/StatefulSet/DaemonSet，DaemonSet 补齐批量重启）；「MFA/TOTP」按其建议入队为下一个高价值项。
> 2026-10-16 更新：① 批量操作已运行时实测通过（colima-xwssd 真实集群：批量缩容/改镜像/重启 + 容器名错误失败分支，UI 与集群状态双重复核）。② **MFA/TOTP 上游早已完整实现**（`pkg/mfa` TOTP、登录 `mfa_code` 挑战、账号设置与登录页 UI、全局 `enableMFA` 默认开启），此前"完全没有"的判断有误；已用一次性测试用户 API 级端到端验证全流程通过（setup 需重输密码 → enable → 无码登录 401 mfa_required → 正确码 204 → 错误码 401 → disable 恢复），otpauth issuer 已改为品牌名（现为 KubeOsprey）。**无需再开发 MFA**。③ 该会话同类过时情报已有两例（批量重启、MFA），吸收其结论前先 grep 代码库确认。
> 2026-10-16 第二轮（三个功能交付并运行时实测，`3dc6142`/`40ed26c`/`07b9791`，main 已同步快进）：**CI/CD webhook** `POST /api/v1/webhooks/helm-upgrade`（API Key + admin 角色；payload cluster/namespace/release + 可选 chartUrl/values/dryRun；复用控制台升级执行路径 `executeUpgrade`，审计走操作日志；CI 用法 = 建 API Key 用户并绑 admin 角色，dryRun 返回渲染 diff）；**首登/重置强制改密**（User.mustChangePassword：建用户与 admin 重置时置位，登录 200 响应带标记，RequireAuth 除改密/whoami/logout/refresh 外全拦截 403 password_change_required，前端 ProtectedRoute 渲染强制改密页、api-client 对该错误自动 reload；坑：ResetPasswordByID 整行 Save 会把标记写回 true——自助改密后必须显式清除，SetMustChangePassword 必须 InvalidateUserCache）；**锁定解锁提示**（429 响应带 retryAfterSeconds，登录页本地化倒计时提示）；**G8 多集群总览** `GET /api/v1/clusters/overview` + `/multi-cluster` 页面（并行聚合各集群 nodes/pods/ns/services 计数与版本，不可达集群降级为 error 条目；卡片点击切换集群；sidebar 应用组新增入口，config version 9→10）。
> 2026-10-16 第三轮（`c160259`）：**角色绑定失效日期已交付**——RoleAssignment 增 `expiresAt`（建/重绑时可传，重复分配视为更新到期时间）；过期判定在 GetUserRoles 匹配时进行（rm.Expiry，无需重新同步即生效），过期绑定不删除、可改期恢复；API Key 用户无角色时登录仍被既有 403 拦截——**先绑角色再做 MFA/expiry 类测试**。
> 2026-10-23 第四轮（`ea6b214`/`192d84e`/`b9607a3`，dev+main 已同步，文档站已更新）：**剩余队列三项全部交付并运行时实测**（8081 测试实例 + dev.db 副本，8080 未动）。① **通知渠道告警/事件轮询**：新包 `pkg/notifypoller`（1 分钟 tick；内存 seen 集合 24h TTL，重启首扫只基线不发送；已静默告警跳过；无订阅者时零开销跳过）；新事件 `alert_firing`/`event_warning`。实测：本地接收器收到 4 条 event_warning（标题 `[集群] Warning 原因 对象`，含聚合计数），同事件生命周期去重正确。② **chart 版本号语义**：`helmutil.UpgradeRequest.ChartVersion`——无 chartUrl 时从 Release 所属仓库目录解析该版本（`loadChartVersion`）；贯通控制台动作、CI webhook 负载、`helm_upgrade_release` 计划工具 args。实测：podinfo 6.15.0 webhook 升级到 6.16.0（rev2），负路径 `9.9.9` 返回干净 400 not found。**坑：无 values 时 ReuseValues=true，跨大版本 values 树结构变化的 chart 会渲染报错（helm --reuse-values 通病）——CI 传 `values:{}` 即重置为 chart 默认**。③ **G6 审计策略 v1**：GeneralSetting 增 `auditRetentionDays`（1–3650，默认 30，原硬编码）+ `auditSkippedModules` CSV；purge 与审计中间件消费（中间件 30s 缓存 skip 集，**读取失败放行照常审计**）。实测：副本库自动迁移出字段；跳过 settings 模块后该模块变更不再入库（启用跳过的那个 PUT 自身也被跳过——策略在 handler 后读取，属预期）；未跳过模块正常记录。**刻意不做 MCP 调用审计**：MCP 工具全只读，调用审计只会刷爆日志。文档站新增告警中心/健康诊断/日志中心/变更计划/批量运维/通知渠道六组页面（中英）+ 真实截图；golangci-lint v2.15.0 + mockey v1.4.8 + 全线 Go 1.27（`03e150b`）。

| 项 | 说明 |
| --- | --- |
| ~~通知渠道：告警/事件轮询~~ | **已交付（`ea6b214`，2026-10-23 实测）**：`pkg/notifypoller` 每分钟轮询，`alert_firing`/`event_warning` 两类事件，渠道表单可订阅；基线 priming + 24h 去重 + 无订阅者零开销 |
| ~~CI/CD webhook 进阶~~ | **chart 版本号语义已交付（`192d84e`，实测）**；webhook 部分完结 |
| ~~G6 审计策略页~~ | **v1 已交付（`b9607a3`，实测）**：保留期可配置 + 按模块跳过（Settings → Audit 策略卡）；MCP 调用审计刻意不做（工具全只读） |
| 对象锚定 Related 关系图 | Kuboard 式深度滑块图；Kite 已有 related 列表 Tab + 全局拓扑页，价值重叠——**明确不做，除非真实需求出现** |
| 终端命令历史面板 | 判定 YAGNI：shell 自带历史（方向键）——**不再入队** |
| 上游同步 | 单向同步：仅 `git fetch upstream` 拉取吸收，不回传 PR。**2026-10-29 起与上游彻底分叉**（module/环境变量/chart 全量改名），上游代码不再能盲合，每条改动需对照评估后移植。每周一 09:00 自动化只报告上游新提交（不合并） |

### 上游吸收轮（2026-11-27，`0d0f457`）

> 对照上游 11-10 以来的 31 个提交（含 v0.18.0），cherry-pick 了 15 个修复类提交到
> `absorb/upstream-2026-11-27` 分支后 ff 进 dev/main；4 处冲突手工合并，决策如下：
>
> | 冲突 | 决策 |
> | --- | --- |
> | `pod_handler.go`（#790 file-browser 归属 vs 我们的 `validatePodPath`） | 保留 fork 的 `validatePodPath`（超集），补上 `user` 提取与 `ExecCommandBuffered` 新签名 `userKey` 参数 |
> | `generic_resource_handler_write.go`（import 块） | 上游带 zxh326 路径 → 换 `fadewalk/kube-osprey` 补 `model`/`rbac` |
> | `cluster_manager.go`（a728ac1 proxy 回退） | 上游 hunk 1（proxyTransport 回退）已由 fork 的 `monitoringRoundTripper` 等价实现 → 只取 hunk 2（defaultContext 陈旧默认重置） |
> | `custom_type.go`（import 块） | 同上换模块路径并补 `gorm`/`schema` |
>
> **吸收清单（15）**：#802 Impersonate-\* 头剥离（**安全：防代理越权**）、#776 metrics 缓存隔离+标签转义、JWT 免重复签名、OAuth 身份隔离+过期 Cookie 清理、OAuth 跨 Provider 复用恢复、#790 file-browser exec 归属、命名空间边界+历史分页校验、删除等待+CR 成功返回、drain 前先 cordon、搜索前缀缓存按资源类型、pod/卷关系发现、集群陈旧默认重置、Helm 列表省略 values/manifest、终端输入超读缓冲、AI 工具上下文保存失败保留。
> ### 上游特性吸收补轮（2026-11-28，`4b911c5`）

- **#742 chart service annotations/labels/dual-stack**（`ba9e22a`）：service 支持 `annotations`、`labels`（与 chart 标准标签合并）、`ipDualStack`（ipFamilies/ipFamilyPolicy）；helm lint/validate + 三开关渲染实测；chart-values 中英文档同步。
- **#795 npm 插件安装/更新/发现**（`4d82e46` + 品牌清扫 `4b911c5`）：`pkg/plugins/npm.go`（npmjs+npmmirror 白名单、sha1 shasum 强制比对、严格 semver、升级 ID 匹配、SDK 兼容检查、2MiB 元数据上限），UI 插件页新增「从 npm 安装」+ 浏览器侧更新发现；`requires.kite`/`requires.kubeOsprey` 双键兼容保留（上游单键错误消息不带 host 版本，保留 fork 侧更详细的版本信息）；发布文档并入「发布到 npm」章节（en 直并、zh 全译）。**端到端实测**（8094 临时实例，已清理）：npmjs/npmmirror 双渠道安装 `@kite-dev/kite-demo-plugin` 均 201（manifest 解析、npm 字段回显、双键 `requires.kite >=0.16.0` 通过）、DELETE 200、重装 201、资产服务 `/plugin-assets/<id>/<ver>/<digest>/mf-manifest.json` 200。npm 上现仅 1 个真插件（demo）；6 个社区插件尚未上 npm，仍走目录渠道。
- 品牌清扫注意：`kite-plugin` npm 关键字、`@kite-dev/plugin-sdk`、`kitehq.dev` 是生态契约不改；控制台指称（文档/i18n 错误消息/目录 UI）已全部 KubeOsprey 化。

**未吸收（特性/生态，需产品决策）**：#755 pod 命令执行 API（此前判定 YAGNI）、侧边栏自定义（#807）、工作负载总览改镜像、默认字体/90% 缩放、插件 SDK 0.18、desktop Linux CI。（#742/#795 已于 2026-11-28 补轮吸收，见上节。）

### 上游吸收轮（2026-12-12，v0.20.0 安全/TLS 批次）

> 对照 `upstream/main`（`bc3fd84`，v0.20.0 + 8 个提交）与 `dev` 的差异，只吸收与 fork 当前架构兼容、无需产品决策的 4 项；AI Workspace、Kubernetes impersonation、remote MCP、AI Helm 全量工具链未合并，避免冲掉本地 AI chatbox / change-plan 工作流。

| 上游 | 本地提交 | 说明 |
| --- | --- | --- |
| #816 代理响应沙箱 | `b44c49d` | Pod/Service 代理响应强制 CSP sandbox + nosniff，剥离 `Set-Cookie`、HSTS、CORS 等 origin 级响应头 |
| #817 YAML 编辑改 merge patch | `13a7620` | 资源 YAML 保存不再回传整份对象，避免 `resourceVersion` 冲突 |
| #818 镜像仓库 SSRF 防护 | `7a695fb` | 镜像标签查询增加 HTTPS、DNS/IP 校验、私网阻断与 `allowedImageRegistries` 白名单；设置页/配置文件可管理 |
| #833 HTTPS/TLS | `816afa6` | `TLS_CERT_FILE` / `TLS_KEY_FILE` 直接提供 HTTPS，证书变更自动重载；Helm `tls.enabled` / `tls.secretName`，探针自动切 HTTPS |

验证：`go build ./...`、`go test ./...`、UI `tsc`、`vitest` 67 用例、`make pre-commit`、`helm lint` + TLS/no-TLS `helm template` 全过；自签证书启动实例 `https://127.0.0.1:18089/healthz` 返回 `{"status":"ok"}`。

### 上游吸收轮（2026-11-11，v0.19.1 已发布）

> 本轮对照评估了上游 10-25 以来的 13 个提交，逐项结论：

| 上游变更 | 结论 |
| --- | --- |
| #779 metrics 路由标签基数爆炸（`df3b4c5`） | **已吸收**：未匹配路由标签归一化为 `unknown`，unlogPath 改在请求路径上匹配；含上游同款单测 |
| #778 静态目录列举禁用（`ac1ce26`） | **自移植**（上游 PR 未合并）：`neuteredFileSystem` 包装，目录 Open 返回 ErrNotExist；8081 实例实测 `/assets/` → 404、真实资源 → 200 |
| #770 Helm 升级加载完整 chart 包 | 无需动作——**已于 10-25 提前吸收**（`69d5626`，RunUpgrade 的 repository 重载 fallback） |
| #771 User-Agent 版本 + exec user | 无需动作——**已提前吸收**（`client.go:154` kube-osprey/<version>，userKey 管道齐全） |
| #780 GetGeneralSetting fail-closed | 无需动作——我们的 fail-closed（`a8f8a73`）更早且等价 |
| #781 NOTES.txt 默认 key 警告 | 跳过——chart 已随机生成 key + fail-closed |
| Kite Desktop beta（#782/#785，`desktop` 分支） | **不跟进，观察**——server-first 定位；desktop 在独立分支未进 main，等上游验证后再评估 |

本轮以 **v0.19.1** 发布（`ac1ce26`，dev/main/tag 三方对齐）：CI/E2E 绿，Release workflow 绿，产物匿名验证（OCI chart `oci://ghcr.io/fadewalk/charts/kube-osprey:0.19.1` 拉取成功、appVersion 盖戳正确、多架构 amd64+arm64 镜像、4 平台二进制）。本地 8081 临时实例冒烟通过（healthz/assets 目录列举/真实资源）。**下一个高价值项：Cluster Agent Token 轮换/吊销/过期**（P1 供应链清单首位）。

### 发布链路（2026-10-17 建立）

此前 release/demo 工作流都有 `repository_owner == 'kite-org'` 门禁，fork 打 tag 不会发布任何产物，README 快速开始装的是上游 Kite 镜像。现已建立 fork 自己的链路：

- **触发**：在 `main` 上推送 `vX.Y.Z` tag（`release.yaml` 门禁改为 `fadewalk`）。版本号延续上游编号，首个 KubeOsprey 版本为 `v0.17.0`。
- **产物**：镜像 `ghcr.io/fadewalk/kube-osprey:{vX.Y.Z,latest}`（linux/amd64+arm64，用 `Dockerfile.binary` 打包 `make cross-compile` 的产物）；Chart `oci://ghcr.io/fadewalk/charts/kite`（名称仍为 `kite`，**版本在 `helm package` 时用 `--version/--app-version` 从 tag 盖戳，`charts/kite/Chart.yaml` 保持上游原样、不要手动 bump**）；二进制 `kube-osprey-{amd64,arm64,darwin-arm64,windows-amd64.exe}-vX.Y.Z.tar.gz` 挂在 GitHub Release（自动生成 release notes）。
- `charts/kite/values.yaml` 的 `image.repository` 已改为 `ghcr.io/fadewalk/kube-osprey`（镜像 tag 默认取 appVersion = 发布 tag；不改的话会去拉上游不存在的 `kite-org/kite:vX.Y.Z`）。这是 chart 目录里唯一的品牌层改动。
- main 每次推送且 CI 通过后，preview 工作流推 `ghcr.io/fadewalk/kube-osprey:main`。
- 已移除推上游维护者 Docker Hub（`zzde/`）的步骤；`update-helm-index` job 仍门禁 kite-org（fork 不维护 gh-pages helm index，只用 OCI）。
- `pkg/version/update_checker.go` 指向 `fadewalk/kube-osprey/releases/latest`，有 release 后更新提示才生效。
- 本地 `upstream` remote 已设 `tagOpt --no-tags`：fork 自有 tag 与上游将来同号 tag 不会在 fetch 时互相覆盖；`scripts/get-version.sh` 据本仓库 tag 算版本。
- 同日修复的两处 CI 常红：`pkg/mfa` TestURL 硬编码 `Kite:`（10-15 改名后一直失败，改用 `issuer` 常量）；E2E 起不来是 `scripts/e2e-start-app.sh` 默认 `KUBE_OSPREY_ENCRYPT_KEY` 只有 23 字符，不满足 fork 自己加的 32 字符下限（`a8f8a73`），已改为 40 字符默认值。
- **`27e2e6c`（v0.17.1）修复 operation_audit 差一错误**：审计中间件预读 4097 字节探测超长 body，但回放时把第 4097 个字节切掉了——所有超过 4KB 的写请求体（kubeconfig 导入、大 YAML apply、webhook payload）都被静默破坏一个字节，kubeconfig 导入表现为 `illegal base64 data at input byte N`，是 key 长度修复后 E2E 仍红的第二个根因。修法：预读字节（含探测字节）全量回放给 handler，审计落库时才单独截断。E2E 最后一次绿在 `7eddcc6`（10-16 快进前），fork 功能线此前的失败分别由 key 长度、本 bug、resource-table 测试缺 Router/mock 叠加造成。
- **E2E 套件破坏已修复（`7771b9b`）**：面上的根因是 fork 的 UI/流程改动让上游 spec 失配——① admin 建号/重置密码现在带 `mustChangePassword` 标记，强制改密页拦截所有"以次要用户登录"的用例（API 用例改经 `/api/users/me/password` 清标记，UI 用例走 `context.request`，与页面渲染时序无关）；② Add Role 对话框改为 Simple/Advanced 两档，spec 先点 Advanced 再驱动列表；③ 资源列表搜索占位符改为按资源动态生成，用 `/^Search\b/i` 匹配；④ kubectl 终端默认关闭（fork 安全加固），spec 从"先开启"开始循环。修复后本地全量 **22 过 / 0 挂 / 8 跳（外部认证需 LDAP/Dex，本地预期跳过）仅 1.3 分钟**；CI 上 external-auth 用例也会执行。上游同号绿灯基线 7eddcc6 为 ~6 分钟。
- **Webhook 审批闸门已交付（`59fc9c5`，2026-10-21）**：新增 `webhookChangePlanMode` 设置（General 设置页新卡片，默认关）。开启后 CI webhook 的 helm upgrade 不再立即执行，而是创建 PENDING 变更计划（client `webhook`）并返回 **202 + planId**；dryRun 仍即时返回 diff。在 Change Plans UI 审批后计划自动执行（执行时按创建者 RBAC 逐步校验，与 chat 计划同机制）。支撑改动：helm 升级核心抽到 `helmutil.RunUpgrade`（handler 变薄壳），新增 `helm_upgrade_release` 计划工具（RBAC = release 命名空间 secrets update；dry-run 标记不支持——预览走 webhook 自带 dryRun）；`autoApplyChatPlan` 扩展为 chat/webhook 两类客户端审批后自动执行。端到端实测：闸门开 → webhook 202 计划 → admin 审批 → 自动执行 → release revision 2；闸门关 → webhook 直接升级 revision 3。
- **docs 站点已发布上线（2026-10-17）**：https://fadewalk.github.io/kube-osprey/ （Pages 已用 API 切到 build_type=workflow，部署 workflow = `.github/workflows/docs-deploy.yml`，push main 且 docs/** 变更时自动构建发布，BASE_PATH=/kube-osprey 驱动 VitePress base）。README 文档链接已全部切到自有站点（kitehq.dev 零残留）。**已移除上游 Umami 统计脚本**（docs 不得向上游统计账户汇报流量）。**23 张产品截图全部重拍**（1580×1167@2x，真实 kind 集群 + demo 负载；仅 AI 三张恢复旧图——重制需配置真实模型提供商）。kube-proxy2 截的是 pod 详情态（端口链接选择器未命中裸 "80"，后续可精修）。docs/screenshots 旧图如需找回在 git 历史（f560483 之前）。
- **E2E flaky 已修（同 `eda7a8b` 提交）**：flaky 用例是 user-password-reset，首败原因是强制改密 helper 里的 `page.reload()` 与登录流程自身导航竞态（`net::ERR_ABORTED`），已用 `expect(...).toPass()` 包裹重试。
- **发布链路 dogfood 验证通过（2026-10-17）**：按 README 路径 `helm install kite oci://ghcr.io/fadewalk/charts/kite --version 0.17.1` 装进一次性 kind 集群，Deployment 正常 rollout、镜像 `ghcr.io/fadewalk/kube-osprey:v0.17.1`、加密 key 经自动生成 Secret 注入并通过 fail-closed 校验、`/healthz` ok、页面标题 KubeOsprey、`/api/v1/version` 返回正确版本且更新检查工作（`hasNewVersion:false`）。验证后已卸载并删除集群。
- **docs/ 站点已品牌清扫（`eda7a8b`）**：中英双语 VitePress 全量替换展示名 Kite → KubeOsprey（88 个文件）；站点配置（title/editLink/socialLinks/sitemap hostname → fadewalk.github.io/kube-osprey）、安装指引改用本 fork 的 OCI chart 与 manifest 地址、chart-values 默认镜像行同步、FAQ 数据共享一节重写（fork 已移除遥测，原文档教人开遥测是失实内容）；Helm 仓库安装方式删除（fork 只发 OCI）。**刻意保留**：`KUBE_OSPREY_*`/charts/kite/`kite` 二进制等代码标识、`kite-cluster-agent` 等 URL slug、上游 agent 镜像默认值 `ghcr.io/kite-org/kite:latest`（即实际部署值）、kitehq.dev 等上游指称。主题组件改名 KiteHome.vue → KubeOspreyHome.vue（css 同步，组件内部 `.kite-home` 类名保留）。`pnpm run docs:build` 通过。**遗留**：docs/screenshots/ 里的截图仍是旧 UI（需跑起应用重新截）。docs 尚未发布到任何 Pages，README 暂继续链接上游 kitehq.dev。

### 本地验证环境（2026-10-13 实测）

- 后端：仓库根 `make kite` → `KUBE_OSPREY_ALLOW_INSECURE_DEFAULTS=true ./kite -v=5`（:8080，version 端点返回真实 v0.16.1-p58）
- 前端：`cd ui && pnpm exec vite --port 5174 --strictPort`（5173 被旧进程占用）；登录 `admin` / `KiteDev#2026`
- 集群：kubectl context `colima-xwssd`（k3s v1.35，kite 注册的是该集群，非默认 colima）
- 本轮全量实测通过项：用户组创建/成员/绑角色/权限继承（API 级证明）、权限矩阵、YAML 导出按钮、事件过滤（删 metrics-server pod 造新事件）、白标三处生效、Pod 条件时间线、嵌套侧边栏独立折叠、面包屑双语、Helm 三版本 diff（本地 helm CLI 造 diffdemo）、终端右键菜单/清屏/自动重连/输入（后端重启模拟断线）
