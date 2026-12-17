# Change Plans

Change Plans add an approval gate in front of sensitive operations. Instead of applying a change immediately, KubeOsprey records it as a plan with explicit steps; an approver reviews and approves it; only then is the change executed, and every applied plan can be rolled back.

![Change Plans](/screenshots/change-plans.png)

## When plans are created

Two switches in **Settings → General** control which operations are gated:

- **AI change plan mode (`aiChangePlanMode`)** — when enabled, write operations requested through the [AI Assistant](./ai-assistant) do not run directly. The assistant records the intended steps as a plan and hands it to a human for approval.
- **Webhook change plan mode (`webhookChangePlanMode`)** — when enabled, Helm upgrades submitted through the CI webhook endpoint (`POST /api/v1/webhooks/helm-upgrade`) are held as pending plans instead of executing immediately. This turns your CI/CD pipeline into a review-before-deploy flow.
- The webhook payload accepts an optional `chartVersion`: the upgrade then pulls that version from the release's repository catalog instead of keeping the current chart. `chartUrl`, when provided, takes precedence; without either, the upgrade re-uses the currently deployed chart with the submitted values.

A third origin is [GPU fault diagnosis](./gpu): findings that carry a remediation attach pre-filled plan steps (quarantine a faulty node, restart a wedged pod), submitted as a pending plan in one click with a `?planId=` deep link straight to the approval detail. `POST /api/v1/change-plans` also accepts hand-built plans (at most 20 steps, tool names restricted to the plan-mutation whitelist).

## Blast Radius

Every step gets a structured impact computed when it is persisted, aggregated into a plan-level blast radius, so the approver sees **before approving** what the change would touch:

- **Per step**: target cluster/namespace/resource, risk level with the reasons behind it, affected replicas and pods, the GPU cards involved, and whether the step is destructive (resource deletion, node drain/deletion).
- **Per plan**: the clusters, namespaces, resources and nodes touched, the affected workload and GPU counts, an aggregate risk level with reasons, and whether any step is destructive.

The impact comes from read-only probes (pods per node, replicas and GPU requests per workload), best-effort and never blocking; it is recomputed as steps are appended. The plan list shows a blast-radius badge summary, and the detail panel expands the full inventory.

## Plan lifecycle

```
created → pending → approved → applying → applied
                  ↘ rejected        ↘ failed
pending → expired (approval not given before the deadline)
```

- A plan contains one or more **steps**, each describing one operation together with its dry-run result, so the approver sees what would happen before approving.
- **Approval requires a separate permission** — the person who created the plan cannot approve it themselves.
- Pending plans expire if no decision is made in time.
- Applied plans support **rollback** (see [Resource History](./resource-history) for the underlying revision trail).

## Notifications

KubeOsprey can push plan events (`plan_pending`, `plan_applied`, `plan_failed`) to DingTalk, WeCom, Feishu, Slack, or a generic webhook. See [Notification Channels](../config/notification-channels).

## API

| Method | Path                                    | Purpose                          |
| ------ | --------------------------------------- | -------------------------------- |
| `GET`  | `/api/v1/change-plans`                  | List plans                       |
| `GET`  | `/api/v1/change-plans/:id`              | Plan detail with steps           |
| `GET`  | `/api/v1/change-plans/pending-count`    | Badge count of pending plans     |
| `POST` | `/api/v1/change-plans`                  | Create a plan (incl. GPU-diagnosis suggested steps) |
| `POST` | `/api/v1/change-plans/:id/approve`      | Approve a pending plan           |
| `POST` | `/api/v1/change-plans/:id/reject`       | Reject a pending plan            |
| `POST` | `/api/v1/change-plans/:id/rollback`     | Roll back an applied plan        |

The page supports a `?planId=` deep link: opening `/change-plans?planId=<id>` expands that plan's approval detail directly, and closing the detail clears the parameter — when jumping over from GPU diagnosis, the approver lands exactly on that plan's review sheet.
