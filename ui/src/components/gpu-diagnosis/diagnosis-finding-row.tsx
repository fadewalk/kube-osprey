import {
  IconChevronDown,
  IconChevronRight,
  IconClock,
  IconWand,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import type { StartupBreakdown } from '@/lib/api/gpu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

import {
  rootCauseTone,
  severityBadge,
  severityStripe,
  severityTone,
  startupStageColors,
  type DiagnosisFinding,
} from './diagnosis-types'

export function FindingSubject({ finding }: { finding: DiagnosisFinding }) {
  const { t } = useTranslation()
  const workload = finding.workload
  const workloadName = workload ? `${workload.kind}/${workload.name}` : ''
  const podName =
    finding.namespace && finding.pod
      ? `${finding.namespace}/${finding.pod}`
      : finding.pod
  const workloadNamespace = workload?.namespace

  if (!finding.node && !workload && !podName) return null

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs">
      {finding.node ? (
        <span className="inline-flex min-w-0 items-center gap-1">
          <span className="text-muted-foreground">
            {t('gpu.diagnosis.nodeLabel')}
          </span>
          <span className="truncate font-mono font-medium">{finding.node}</span>
        </span>
      ) : null}
      {workloadName ? (
        <span
          className="inline-flex min-w-0 items-center gap-1"
          title={(workload?.chain ?? []).join(' <- ')}
        >
          <span className="text-muted-foreground">
            {t('gpu.diagnosis.workloadLabel')}
          </span>
          <span className="truncate font-mono font-medium">{workloadName}</span>
        </span>
      ) : null}
      {podName ? (
        <span className="inline-flex min-w-0 items-center gap-1">
          <span className="text-muted-foreground">
            {t('gpu.diagnosis.podLabel')}
          </span>
          <span className="truncate font-mono">
            {workloadNamespace && !podName.includes('/')
              ? `${workloadNamespace}/${podName}`
              : podName}
          </span>
        </span>
      ) : null}
    </div>
  )
}

export function StartupBreakdownBar({
  startup,
}: {
  startup: StartupBreakdown
}) {
  const { t } = useTranslation()
  const stages = startup.stages ?? []
  const total =
    startup.totalSeconds > 0
      ? startup.totalSeconds
      : stages.reduce((sum, stage) => sum + stage.seconds, 0)
  if (stages.length === 0 || total <= 0) return null

  return (
    <div className="space-y-1.5">
      <p className="flex flex-wrap items-center gap-2 text-[11px] font-medium text-muted-foreground">
        <IconClock className="h-3.5 w-3.5" />
        {t('gpu.diagnosis.startup.title', {
          seconds: total.toFixed(1),
        })}
        {startup.dominant ? (
          <Badge
            variant="outline"
            className="border-amber-500/50 text-[10px] text-amber-600"
          >
            {t('gpu.diagnosis.startup.dominant', {
              stage: t(`gpu.diagnosis.startup.stages.${startup.dominant}`, {
                defaultValue: startup.dominant,
              }),
            })}
          </Badge>
        ) : null}
      </p>
      <div className="flex h-2.5 w-full overflow-hidden rounded-full bg-muted">
        {stages.map((stage, index) => (
          <div
            key={`${stage.name}-${index}`}
            className={`h-full ${
              stage.name === startup.dominant
                ? 'bg-amber-500'
                : startupStageColors[index % startupStageColors.length]
            }`}
            style={{
              width: `${Math.max((stage.seconds / total) * 100, stage.seconds > 0 ? 2 : 0)}%`,
            }}
            title={`${t(`gpu.diagnosis.startup.stages.${stage.name}`, { defaultValue: stage.name })}: ${stage.seconds.toFixed(1)}s${stage.ongoing ? ` · ${t('gpu.diagnosis.startup.ongoing')}` : ''}${stage.detail ? ` · ${stage.detail}` : ''}`}
          />
        ))}
      </div>
      <div className="flex flex-wrap gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
        {stages.map((stage, index) => (
          <span
            key={`legend-${stage.name}-${index}`}
            className="inline-flex items-center gap-1"
          >
            <span
              className={`h-2 w-2 rounded-sm ${
                stage.name === startup.dominant
                  ? 'bg-amber-500'
                  : startupStageColors[index % startupStageColors.length]
              }`}
            />
            {t(`gpu.diagnosis.startup.stages.${stage.name}`, {
              defaultValue: stage.name,
            })}
            <span className="tabular-nums">{stage.seconds.toFixed(1)}s</span>
            {stage.ongoing ? (
              <span className="animate-pulse text-amber-600">
                {t('gpu.diagnosis.startup.ongoing')}
              </span>
            ) : null}
          </span>
        ))}
      </div>
    </div>
  )
}

export function FindingRow({
  finding,
  open,
  onToggle,
  onOpenPlan,
}: {
  finding: DiagnosisFinding
  open: boolean
  onToggle: () => void
  onOpenPlan: (finding: DiagnosisFinding) => void
}) {
  const { t, i18n } = useTranslation()
  const codeTitle = t(`gpu.diagnosis.codes.${finding.code}.title`, {
    defaultValue: finding.code,
  })
  const genericReasonCodes = new Set([
    'node_not_ready',
    'node_quarantined',
    'device_plugin_missing',
    'kueue_stopped',
    'kueue_pending',
    'volcano_gang_incomplete',
  ])
  const reason =
    finding.code === 'workload_pending' && finding.reason
      ? t(`gpu.reasons.${finding.reason}`, { defaultValue: finding.reason })
      : finding.reason && !genericReasonCodes.has(finding.code)
        ? t(`gpu.diagnosis.reasons.${finding.reason}`, {
            defaultValue: finding.reason,
          })
        : ''
  const evidence = finding.evidence ?? []
  const actions = finding.actions ?? []
  const xids = finding.xids ?? []
  const hasDetails =
    evidence.length > 0 ||
    actions.length > 0 ||
    !!finding.advice ||
    !!finding.startup ||
    !!finding.suggestedPlan

  const formatTime = (value?: string) => {
    if (!value) return ''
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return value
    return date.toLocaleString(i18n.language, {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    })
  }

  return (
    <div
      className={`relative overflow-hidden rounded-md border ${severityTone[finding.severity] ?? ''}`}
    >
      <div
        className={`absolute inset-y-0 left-0 w-1 ${
          severityStripe[finding.severity] ?? 'bg-muted'
        }`}
      />
      <button
        type="button"
        className="flex w-full items-start gap-3 py-3 pr-3 pl-4 text-left transition-colors hover:bg-muted/30"
        onClick={onToggle}
        aria-expanded={open}
      >
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <Badge
              variant="outline"
              className={`text-[10px] ${severityBadge[finding.severity] ?? ''}`}
            >
              {t(`gpu.diagnosis.severities.${finding.severity}`, {
                defaultValue: finding.severity,
              })}
            </Badge>
            <span className="text-sm font-medium">{codeTitle}</span>
            <span className="text-[10px] text-muted-foreground">
              {t(`gpu.diagnosis.categories.${finding.category}`, {
                defaultValue: finding.category,
              })}
            </span>
            {reason ? (
              <Badge variant="outline" className="font-mono text-[10px]">
                {reason}
              </Badge>
            ) : null}
            {finding.rootCauseCategory ? (
              <Badge
                variant="outline"
                className={`text-[10px] ${
                  rootCauseTone[finding.rootCauseCategory] ?? ''
                }`}
              >
                {t(`gpu.diagnosis.rootCauses.${finding.rootCauseCategory}`, {
                  defaultValue: finding.rootCauseCategory,
                })}
              </Badge>
            ) : null}
            {xids.map((xid) => (
              <Badge
                key={xid}
                variant="outline"
                className="border-destructive/50 font-mono text-[10px] text-destructive"
              >
                Xid {xid}
              </Badge>
            ))}
            {finding.engine ? (
              <Badge
                variant="secondary"
                className="text-[10px]"
                title={t('gpu.diagnosis.engineHint')}
              >
                {t(`gpu.diagnosis.engines.${finding.engine}`, {
                  defaultValue: finding.engine,
                })}
              </Badge>
            ) : null}
            {finding.logsChecked === false ? (
              <Badge
                variant="outline"
                className="border-amber-500/50 text-[10px] text-amber-600"
                title={t('gpu.diagnosis.logsSkippedHint')}
              >
                {t('gpu.diagnosis.logsSkipped')}
              </Badge>
            ) : null}
          </div>
          <FindingSubject finding={finding} />
        </div>
        {hasDetails ? (
          <span className="mt-0.5 flex shrink-0 items-center gap-1 text-[11px] text-muted-foreground">
            {finding.suggestedPlan ? (
              <IconWand
                className="h-3.5 w-3.5 text-primary"
                title={t('gpu.diagnosis.plan.button')}
              />
            ) : null}
            {evidence.length > 0
              ? t('gpu.diagnosis.evidenceCount', { count: evidence.length })
              : null}
            {open ? (
              <IconChevronDown className="h-4 w-4" />
            ) : (
              <IconChevronRight className="h-4 w-4" />
            )}
          </span>
        ) : null}
      </button>

      {open && hasDetails ? (
        <div className="space-y-3 border-t border-border/60 bg-background/60 px-4 py-3">
          {evidence.length > 0 ? (
            <div className="space-y-1.5">
              <p className="text-[11px] font-medium text-muted-foreground">
                {t('gpu.diagnosis.evidence')}
              </p>
              <div className="space-y-1.5">
                {evidence.map((item, index) => (
                  <div
                    key={`${item.kind}-${item.ref}-${index}`}
                    className="flex gap-2 rounded-md border bg-muted/30 px-2.5 py-2 text-xs"
                  >
                    <Badge
                      variant="outline"
                      className="h-fit shrink-0 text-[10px]"
                    >
                      {t(`gpu.diagnosis.evidenceKinds.${item.kind}`, {
                        defaultValue: item.kind,
                      })}
                    </Badge>
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                        <span className="font-mono break-all">{item.ref}</span>
                        {item.count && item.count > 0 ? (
                          <span className="text-[10px] text-muted-foreground tabular-nums">
                            ×{item.count}
                          </span>
                        ) : null}
                        {item.lastSeen ? (
                          <span className="text-[10px] text-muted-foreground">
                            {formatTime(item.lastSeen)}
                          </span>
                        ) : null}
                      </div>
                      {item.message ? (
                        <p className="font-mono text-[11px] break-words whitespace-pre-wrap text-muted-foreground">
                          {item.message}
                        </p>
                      ) : null}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ) : null}

          {actions.length > 0 ? (
            <div className="space-y-1.5">
              <p className="text-[11px] font-medium text-muted-foreground">
                {t('gpu.diagnosis.actionsTitle')}
              </p>
              <ol className="grid gap-1 text-xs sm:grid-cols-2">
                {actions.map((action, index) => (
                  <li
                    key={`${action}-${index}`}
                    className="flex items-start gap-2 rounded-md bg-muted/20 px-2 py-1.5"
                  >
                    <span className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-muted text-[10px] text-muted-foreground tabular-nums">
                      {index + 1}
                    </span>
                    <span>
                      {t(`gpu.diagnosis.actions.${action}`, {
                        defaultValue: action,
                      })}
                    </span>
                  </li>
                ))}
              </ol>
            </div>
          ) : null}

          {finding.advice ? (
            <div className="rounded-md border border-primary/30 bg-primary/5 px-2.5 py-2 text-xs">
              <p className="text-[11px] font-medium text-primary">
                {t('gpu.diagnosis.adviceTitle')}
              </p>
              <p className="mt-0.5">{finding.advice}</p>
            </div>
          ) : null}

          {finding.startup ? (
            <StartupBreakdownBar startup={finding.startup} />
          ) : null}

          {finding.suggestedPlan ? (
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2.5">
              <div className="min-w-0 text-xs">
                <p className="truncate font-medium">
                  {finding.suggestedPlan.title}
                </p>
                <p className="text-[11px] text-muted-foreground">
                  {t('gpu.diagnosis.plan.stepCount', {
                    count: finding.suggestedPlan.steps.length,
                  })}
                </p>
              </div>
              <Button
                variant="outline"
                size="sm"
                className="shrink-0"
                onClick={() => onOpenPlan(finding)}
              >
                <IconWand className="h-3.5 w-3.5" />
                {t('gpu.diagnosis.plan.button')}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
