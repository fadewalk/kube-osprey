# 变更计划

变更计划（Change Plan）为敏感操作增加审批闸门：变更不再立即执行，而是先记录为带明确步骤的计划，由审批人审核通过后才执行，且每个已执行的计划都支持回滚。

![变更计划](/screenshots/change-plans.png)

## 计划何时产生

**Settings → General** 中的两个开关控制哪些操作需要走计划：

- **AI 变更计划模式（`aiChangePlanMode`）**：启用后，通过 [AI 助手](./ai-assistant)发起的写操作不再直接执行。助手把意图操作记录为计划，交由人工审批。
- **Webhook 变更计划模式（`webhookChangePlanMode`）**：启用后，通过 CI webhook 接口（`POST /api/v1/webhooks/helm-upgrade`）提交的 Helm 升级会挂起为待审批计划而非立即执行，把 CI/CD 流水线变成"先审批、后部署"的流程。
- Webhook 负载支持可选的 `chartVersion`：升级时从 Release 所属仓库目录中拉取该版本，而不是沿用当前 Chart。若同时提供 `chartUrl` 则以 `chartUrl` 为准；两者都缺省时，使用当前已部署的 Chart 配合提交的 values 升级。

第三个来源是 [GPU 故障诊断](./gpu)：诊断报告中带修复建议的 Finding 附带预填好的计划步骤（隔离故障节点、重启卡死 Pod），一键提交为待审批计划，并携带 `?planId=` 参数直达审批详情。`POST /api/v1/change-plans` 也接受手工构造的计划（每计划最多 20 步，工具名须在计划变更白名单内）。

## 影响面分析（Blast Radius）

每个步骤落库时都会计算一份结构化影响，聚合成计划级的影响面分析，审批人**在批准之前**就能看到这一变更会波及什么：

- **步骤级**：目标集群/命名空间/资源、风险等级与判定原因、受影响的副本数与 Pod 数、涉及的 GPU 卡数、是否为破坏性步骤（删除资源、drain/删除节点）。
- **计划级**：波及的集群、命名空间、资源与节点清单，受影响的工作负载数与 GPU 卡数，综合风险等级与原因列表，以及是否含破坏性步骤。

影响数据来自只读探测（按节点统计 Pod、按 workload 统计副本与 GPU 请求），尽力而为、失败不阻塞；步骤追加时自动重算。计划列表以角标呈现影响面摘要，详情面板展开完整清单。

## 计划生命周期

```
created → pending → approved → applying → applied
                  ↘ rejected        ↘ failed
pending → expired（超时未审批）
```

- 一个计划包含一个或多个**步骤**，每个步骤描述一次操作及其 dry-run 结果，审批人批准前就能看到会发生什么。
- **审批需要独立权限**——计划的创建者不能审批自己的计划。
- 待审批计划超时未处理会自动过期。
- 已执行的计划支持**回滚**（底层修订记录见[资源历史](./resource-history)）。

## 通知

KubeOsprey 可以把计划事件（`plan_pending`、`plan_applied`、`plan_failed`）推送到钉钉、企业微信、飞书、Slack 或通用 webhook。参见[通知渠道](../config/notification-channels)。

## API

| 方法   | 路径                                    | 用途                     |
| ------ | --------------------------------------- | ------------------------ |
| `GET`  | `/api/v1/change-plans`                  | 计划列表                 |
| `GET`  | `/api/v1/change-plans/:id`              | 计划详情（含步骤）       |
| `GET`  | `/api/v1/change-plans/pending-count`    | 待审批数量（角标）       |
| `POST` | `/api/v1/change-plans`                  | 创建计划（含 GPU 诊断建议步骤） |
| `POST` | `/api/v1/change-plans/:id/approve`      | 审批通过                 |
| `POST` | `/api/v1/change-plans/:id/reject`       | 拒绝                     |
| `POST` | `/api/v1/change-plans/:id/rollback`     | 回滚已执行的计划         |

页面支持 `?planId=` 深链：打开 `/change-plans?planId=<id>` 直接展开该计划的审批详情，关闭详情时参数自动清除——从 GPU 诊断跳转过来时，审批人落地的就是这份计划的审核页。
