import { useState } from 'react'
import {
  IconAlertTriangle,
  IconChevronDown,
  IconChevronRight,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

export interface QueueWorkloadRef {
  kind: string
  name: string
  namespace: string
  group?: string
  chain?: string[]
}

export interface QueueBlocker {
  reason: string
  resource?: string
  count?: number
  detail?: string
  pods?: number
}

export interface QueuedPod {
  namespace: string
  pod: string
  gpu: number
  reason: string
  message?: string
  age?: string
  since?: string
  ownerKind?: string
  ownerName?: string
  hint?: string
  blockers?: QueueBlocker[]
  groupKey?: string
  priority?: number
  priorityClassName?: string
  workload?: QueueWorkloadRef
}

export interface QueuedWorkloadGroup {
  key: string
  namespace: string
  workload?: QueueWorkloadRef
  pod?: string
  pods: number
  gpus: number
  primaryReason: string
  blockers?: QueueBlocker[]
  age?: string
  since?: string
}

export interface QueueSummary {
  pendingPods: number
  pendingWorkloads: number
  requestedGpus: number
  reasonCounts?: Record<string, number>
}

export interface QueueReport {
  pods: QueuedPod[]
  workloads: QueuedWorkloadGroup[]
  summary: QueueSummary
}

const reasonBadgeTone = (reason: string) =>
  reason === 'InsufficientGPU' || reason === 'QuotaExceeded'
    ? 'border-amber-500/50 bg-amber-500/10 text-amber-700 dark:text-amber-400'
    : ''

function BlockerRow({ blocker }: { blocker: QueueBlocker }) {
  const { t } = useTranslation()
  const reasonLabel = t(`gpu.reasons.${blocker.reason}`, {
    defaultValue: blocker.reason,
  })
  return (
    <div className="flex flex-wrap items-start gap-x-2 gap-y-1 rounded-md bg-muted/30 px-2.5 py-1.5 text-xs">
      <Badge
        variant="outline"
        className={`text-[10px] ${reasonBadgeTone(blocker.reason)}`}
      >
        {reasonLabel}
      </Badge>
      {blocker.resource ? (
        <span className="font-mono text-[11px]">{blocker.resource}</span>
      ) : null}
      {blocker.pods ? (
        <span className="text-[11px] text-muted-foreground tabular-nums">
          {t('gpu.queue.reportedByPods', { count: blocker.pods })}
        </span>
      ) : null}
      {blocker.count ? (
        <span className="text-[11px] text-muted-foreground tabular-nums">
          {t('gpu.queue.nodesBlocked', { count: blocker.count })}
        </span>
      ) : null}
      {blocker.detail ? (
        <span className="w-full font-mono text-[11px] break-words text-muted-foreground">
          {blocker.detail}
        </span>
      ) : null}
    </div>
  )
}

function WorkloadRow({
  group,
  members,
  open,
  onToggle,
}: {
  group: QueuedWorkloadGroup
  members: QueuedPod[]
  open: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation()
  const workload = group.workload
  const title = workload
    ? `${workload.kind}/${workload.name}`
    : (group.pod ?? '—')
  const primaryReasonLabel = t(`gpu.reasons.${group.primaryReason}`, {
    defaultValue: group.primaryReason,
  })
  const blockers = group.blockers ?? []
  const singlePod = members.length === 1 ? members[0] : undefined
  const hasMultiple = members.length > 1
  const priorityClass = members.find(
    (pod) => pod.priorityClassName
  )?.priorityClassName

  return (
    <div className="overflow-hidden rounded-md border">
      <div className="space-y-2 p-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-sm font-medium break-all">
                {title}
              </span>
              <Badge
                variant="outline"
                className={`text-[10px] ${reasonBadgeTone(group.primaryReason)}`}
              >
                {primaryReasonLabel}
              </Badge>
              {!workload ? (
                <Badge variant="outline" className="text-[10px]">
                  {t('gpu.queue.standalone')}
                </Badge>
              ) : null}
            </div>
            <p className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-muted-foreground">
              <span>{group.namespace}</span>
              <span>{t('gpu.queue.podCount', { count: group.pods })}</span>
              <span>{t('gpu.queue.gpuRequest', { count: group.gpus })}</span>
              {priorityClass ? (
                <span className="font-mono">
                  {t('gpu.queue.priorityClass')}: {priorityClass}
                </span>
              ) : null}
            </p>
          </div>
          {group.age ? (
            <span className="shrink-0 text-[11px] text-muted-foreground">
              {t('gpu.queue.waitingAge', { age: group.age })}
            </span>
          ) : null}
        </div>

        <p className="text-xs text-muted-foreground">
          {t(`gpu.queue.hints.${group.primaryReason}`, {
            defaultValue: t('gpu.queue.hints.Unknown'),
          })}
        </p>

        {blockers.length > 0 ? (
          <div className="space-y-1">
            <p className="text-[11px] font-medium text-muted-foreground">
              {t('gpu.queue.blockers')}
            </p>
            <div className="space-y-1">
              {blockers.map((blocker, index) => (
                <BlockerRow
                  key={`${blocker.reason}-${blocker.resource ?? ''}-${index}`}
                  blocker={blocker}
                />
              ))}
            </div>
          </div>
        ) : null}

        {singlePod?.message ? (
          <div className="space-y-1">
            <p className="text-[11px] font-medium text-muted-foreground">
              {t('gpu.queue.rawMessage')}
            </p>
            <p className="rounded-md bg-muted/30 px-2.5 py-1.5 font-mono text-[11px] break-words whitespace-pre-wrap text-muted-foreground">
              {singlePod.message}
            </p>
          </div>
        ) : null}

        {hasMultiple ? (
          <div className="space-y-2">
            <Button
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={onToggle}
              aria-expanded={open}
            >
              {open ? (
                <IconChevronDown className="h-3.5 w-3.5" />
              ) : (
                <IconChevronRight className="h-3.5 w-3.5" />
              )}
              {open
                ? t('gpu.queue.hidePods')
                : t('gpu.queue.showPods', { count: members.length })}
            </Button>
            {open ? (
              <div className="space-y-1.5 border-t border-border/60 pt-2">
                {members.map((pod) => (
                  <div
                    key={`${pod.namespace}/${pod.pod}`}
                    className="rounded-md bg-muted/20 px-2.5 py-2 text-xs"
                  >
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                      <span className="font-mono font-medium">{pod.pod}</span>
                      <span className="text-[11px] text-muted-foreground">
                        {t('gpu.queue.gpuRequest', { count: pod.gpu })}
                      </span>
                      {pod.age ? (
                        <span className="text-[11px] text-muted-foreground">
                          {t('gpu.queue.waitingAge', { age: pod.age })}
                        </span>
                      ) : null}
                      {pod.priorityClassName ? (
                        <span className="font-mono text-[10px] text-muted-foreground">
                          {pod.priorityClassName}
                        </span>
                      ) : null}
                      <Badge
                        variant="outline"
                        className={`text-[10px] ${reasonBadgeTone(pod.reason)}`}
                      >
                        {t(`gpu.reasons.${pod.reason}`, {
                          defaultValue: pod.reason,
                        })}
                      </Badge>
                    </div>
                    {pod.message ? (
                      <p className="mt-1 font-mono text-[11px] break-words whitespace-pre-wrap text-muted-foreground">
                        {pod.message}
                      </p>
                    ) : null}
                  </div>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}

export function GpuQueue({
  report,
  loading,
}: {
  report?: QueueReport
  loading?: boolean
}) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

  const workloads = report?.workloads ?? []
  const pods = report?.pods ?? []
  const summary = report?.summary
  const reasonCounts = Object.entries(summary?.reasonCounts ?? {})
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1])

  const membersFor = (group: QueuedWorkloadGroup) =>
    pods.filter(
      (pod) =>
        pod.groupKey === group.key ||
        (!pod.groupKey && workloadKey(pod) === group.key)
    )

  return (
    <Card>
      <CardHeader className="gap-2 pb-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <div className="flex items-center gap-2">
              <IconAlertTriangle className="h-4 w-4 text-muted-foreground" />
              <CardTitle className="text-sm">{t('gpu.queue.title')}</CardTitle>
            </div>
            <p className="mt-1 max-w-3xl text-xs text-muted-foreground">
              {t('gpu.queue.description')}
            </p>
          </div>
          {summary && summary.pendingPods > 0 ? (
            <span className="text-xs text-muted-foreground">
              {t('gpu.queue.summary', {
                workloads: summary.pendingWorkloads,
                pods: summary.pendingPods,
                gpus: summary.requestedGpus,
              })}
            </span>
          ) : null}
        </div>
        {reasonCounts.length > 0 ? (
          <div className="flex flex-wrap gap-1.5">
            {reasonCounts.map(([reason, count]) => (
              <Badge
                key={reason}
                variant="outline"
                className={`text-[10px] ${reasonBadgeTone(reason)}`}
              >
                {t(`gpu.reasons.${reason}`, { defaultValue: reason })}
                <span className="ml-0.5 tabular-nums">{count}</span>
              </Badge>
            ))}
          </div>
        ) : null}
      </CardHeader>
      <CardContent>
        {loading && !report ? (
          <div className="space-y-2">
            {[0, 1].map((row) => (
              <div
                key={row}
                className="h-20 animate-pulse rounded-md border bg-muted/30"
              />
            ))}
          </div>
        ) : workloads.length === 0 ? (
          <p className="py-3 text-sm text-muted-foreground">
            {t('gpu.queue.empty')}
          </p>
        ) : (
          <div className="space-y-2">
            {workloads.map((group) => (
              <WorkloadRow
                key={group.key}
                group={group}
                members={membersFor(group)}
                open={!!expanded[group.key]}
                onToggle={() =>
                  setExpanded((current) => ({
                    ...current,
                    [group.key]: !current[group.key],
                  }))
                }
              />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function workloadKey(pod: QueuedPod) {
  if (pod.workload) {
    return `workload:${pod.workload.namespace || pod.namespace}/${pod.workload.kind}/${pod.workload.name}`
  }
  return `pod:${pod.namespace}/${pod.pod}`
}
