import { useMemo, useState } from 'react'
import {
  IconActivity,
  IconAlertTriangle,
  IconChevronDown,
  IconChevronRight,
  IconCircleCheck,
  IconClock,
  IconRefresh,
  IconSearch,
  IconWand,
} from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { createChangePlan } from '@/lib/api/changeplans'
import {
  withClusterArg,
  type StartupBreakdown,
  type SuggestedChangePlan,
} from '@/lib/api/gpu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

export interface DiagnosisWorkloadRef {
  kind: string
  name: string
  namespace: string
  group?: string
  chain?: string[]
}

export interface DiagnosisEvidence {
  kind: string
  ref: string
  message?: string
  count?: number
  lastSeen?: string
}

export interface DiagnosisFinding {
  id: string
  severity: 'critical' | 'warning' | 'info'
  category: string
  code: string
  node?: string
  namespace?: string
  pod?: string
  workload?: DiagnosisWorkloadRef
  reason?: string
  evidence?: DiagnosisEvidence[]
  actions?: string[]
  // Causal-engine enrichment (pkg/gpu/causal.go): all omitempty on the wire.
  rootCauseCategory?: string
  xids?: number[]
  advice?: string
  engine?: string
  logsChecked?: boolean
  startup?: StartupBreakdown
  suggestedPlan?: SuggestedChangePlan
}

export interface DiagnosisReport {
  cluster?: string
  generatedAt: string
  summary: {
    critical: number
    warning: number
    info: number
    nodesAffected: number
    workloadsAffected: number
    nodes: number
    healthyNodes: number
    totalGpus: number
    freeGpus: number
  }
  findings: DiagnosisFinding[]
  notes?: string[]
}

type SeverityFilter = 'all' | 'critical' | 'warning' | 'info'
type CategoryFilter = 'all' | 'node' | 'hardware' | 'scheduling' | 'workload'

const PAGE_SIZE = 20
const SEVERITIES: SeverityFilter[] = ['all', 'critical', 'warning', 'info']
const CATEGORIES: CategoryFilter[] = [
  'all',
  'node',
  'hardware',
  'scheduling',
  'workload',
]

const severityTone: Record<string, string> = {
  critical: 'border-destructive/40 bg-destructive/5',
  warning: 'border-amber-500/40 bg-amber-500/5',
  info: 'border-border bg-muted/20',
}

const severityBadge: Record<string, string> = {
  critical: 'border-transparent bg-destructive text-white',
  warning: 'border-amber-500/50 text-amber-600',
  info: '',
}

const severityStripe: Record<string, string> = {
  critical: 'bg-destructive',
  warning: 'bg-amber-500',
  info: 'bg-muted-foreground/40',
}

const severityText: Record<string, string> = {
  critical: 'text-destructive',
  warning: 'text-amber-600',
  info: 'text-muted-foreground',
}

// Root-cause categories (pkg/gpu/causal.go RootCause* constants). Tone mirrors
// how actionable the cause is: hardware needs node isolation, CUDA/software
// needs a code fix, the rest are capacity or timing issues.
const rootCauseTone: Record<string, string> = {
  hardware_fault: 'border-destructive/50 text-destructive',
  software_cuda_error: 'border-blue-500/50 text-blue-600 dark:text-blue-400',
  memory_exhaustion: 'border-amber-500/50 text-amber-600',
  collective_timeout:
    'border-purple-500/50 text-purple-600 dark:text-purple-400',
  inference_capacity: 'border-cyan-500/50 text-cyan-600 dark:text-cyan-400',
  image_pull: 'border-muted-foreground/40 text-muted-foreground',
  scheduling_wait: 'border-muted-foreground/40 text-muted-foreground',
  model_load: 'border-muted-foreground/40 text-muted-foreground',
  unknown_xid: 'border-destructive/50 text-destructive',
}

const startupStageColors = [
  'bg-slate-400/70',
  'bg-blue-500/70',
  'bg-cyan-500/70',
  'bg-purple-500/70',
  'bg-amber-500/70',
]

const filterButtonTone = (active: boolean) =>
  active
    ? 'border-primary bg-primary/10 text-foreground'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'

function FindingSubject({ finding }: { finding: DiagnosisFinding }) {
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

function StartupBreakdownBar({ startup }: { startup: StartupBreakdown }) {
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

function FindingRow({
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

export function GpuDiagnosis({
  report,
  loading,
  error,
  onRetry,
  cluster,
}: {
  report?: DiagnosisReport
  loading: boolean
  error?: string
  onRetry: () => void
  /** Currently viewed cluster; injected into every suggested-plan step. */
  cluster?: string
}) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [severity, setSeverity] = useState<SeverityFilter>('all')
  const [category, setCategory] = useState<CategoryFilter>('all')
  const [query, setQuery] = useState('')
  const [limit, setLimit] = useState(PAGE_SIZE)
  const [overrides, setOverrides] = useState<Record<string, boolean>>({})
  const [planFinding, setPlanFinding] = useState<DiagnosisFinding | null>(null)

  const createPlanMutation = useMutation({
    mutationFn: async (finding: DiagnosisFinding) => {
      const suggested = finding.suggestedPlan
      if (!suggested) {
        throw new Error('finding has no suggested plan')
      }
      return createChangePlan({
        description: [suggested.title, suggested.summary]
          .filter(Boolean)
          .join(' — '),
        steps: withClusterArg(suggested.steps, cluster),
      })
    },
    onSuccess: (plan) => {
      setPlanFinding(null)
      queryClient.invalidateQueries({ queryKey: ['change-plans'] })
      toast.success(t('gpu.diagnosis.plan.created', { id: plan.id }))
      navigate(`/change-plans?planId=${plan.id}`)
    },
    onError: (mutationError) => {
      toast.error(
        t('gpu.diagnosis.plan.failed', {
          message:
            mutationError instanceof Error
              ? mutationError.message
              : String(mutationError),
        })
      )
    },
  })

  const findings = useMemo(() => report?.findings ?? [], [report])
  const summary = report?.summary
  const generatedAt = report?.generatedAt
    ? new Date(report.generatedAt).toLocaleTimeString(i18n.language, {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
      })
    : ''

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase()
    return findings.filter((finding) => {
      if (severity !== 'all' && finding.severity !== severity) return false
      if (category !== 'all' && finding.category !== category) return false
      if (!needle) return true
      const haystack = [
        finding.code,
        finding.node,
        finding.namespace,
        finding.pod,
        finding.reason,
        finding.rootCauseCategory,
        finding.advice,
        finding.engine,
        ...(finding.xids ?? []).map((xid) => `xid ${xid}`),
        finding.workload?.kind,
        finding.workload?.name,
        ...(finding.evidence ?? []).flatMap((item) => [
          item.ref,
          item.message,
          item.kind,
        ]),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      return haystack.includes(needle)
    })
  }, [findings, severity, category, query])

  const hasFilters =
    severity !== 'all' || category !== 'all' || query.trim() !== ''
  const visible = filtered.slice(0, limit)
  const filtersActive = hasFilters

  const changeFilter = (update: () => void) => {
    update()
    setLimit(PAGE_SIZE)
    setOverrides({})
  }

  const resetFilters = () => {
    setSeverity('all')
    setCategory('all')
    setQuery('')
    setLimit(PAGE_SIZE)
    setOverrides({})
  }

  const severityCounts: Record<SeverityFilter, number> = {
    all: findings.length,
    critical: summary?.critical ?? 0,
    warning: summary?.warning ?? 0,
    info: summary?.info ?? 0,
  }

  const categoryCounts = useMemo(() => {
    const counts: Record<string, number> = {}
    for (const finding of findings) {
      counts[finding.category] = (counts[finding.category] ?? 0) + 1
    }
    return counts
  }, [findings])

  return (
    <Card className="overflow-hidden">
      <CardHeader className="gap-2 pb-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <IconActivity className="h-4 w-4 text-muted-foreground" />
              <CardTitle className="text-sm">
                {t('gpu.diagnosis.title')}
              </CardTitle>
              <Badge variant="outline" className="text-[10px] font-normal">
                {t('gpu.diagnosis.readOnly')}
              </Badge>
            </div>
            <p className="mt-1 max-w-3xl text-xs text-muted-foreground">
              {t('gpu.diagnosis.description')}
            </p>
          </div>
          <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
            {generatedAt ? (
              <span>
                {t('gpu.diagnosis.generatedAt', { time: generatedAt })}
              </span>
            ) : null}
            <Button
              variant="ghost"
              size="sm"
              className="h-7 px-2"
              onClick={onRetry}
              disabled={loading}
            >
              <IconRefresh
                className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`}
              />
              {t('gpu.diagnosis.retry')}
            </Button>
          </div>
        </div>

        {summary && !error ? (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
            <button
              type="button"
              className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 transition-colors ${filterButtonTone(severity === 'critical')}`}
              onClick={() =>
                changeFilter(() =>
                  setSeverity(severity === 'critical' ? 'all' : 'critical')
                )
              }
            >
              <span
                className={`font-semibold tabular-nums ${severityText.critical}`}
              >
                {summary.critical}
              </span>
              {t('gpu.diagnosis.severities.critical')}
            </button>
            <button
              type="button"
              className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 transition-colors ${filterButtonTone(severity === 'warning')}`}
              onClick={() =>
                changeFilter(() =>
                  setSeverity(severity === 'warning' ? 'all' : 'warning')
                )
              }
            >
              <span
                className={`font-semibold tabular-nums ${severityText.warning}`}
              >
                {summary.warning}
              </span>
              {t('gpu.diagnosis.severities.warning')}
            </button>
            <button
              type="button"
              className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 transition-colors ${filterButtonTone(severity === 'info')}`}
              onClick={() =>
                changeFilter(() =>
                  setSeverity(severity === 'info' ? 'all' : 'info')
                )
              }
            >
              <span className="font-semibold tabular-nums">{summary.info}</span>
              {t('gpu.diagnosis.severities.info')}
            </button>

            <span className="hidden h-4 w-px bg-border sm:block" />

            <span className="text-muted-foreground">
              {t('gpu.diagnosis.summary.nodesAffected')}{' '}
              <span className="font-medium text-foreground tabular-nums">
                {t('gpu.diagnosis.summary.nodesAffectedValue', {
                  affected: summary.nodesAffected,
                  total: summary.nodes,
                })}
              </span>
              <span className="ml-1 text-[11px]">
                (
                {t('gpu.diagnosis.summary.healthy', {
                  count: summary.healthyNodes,
                })}
                )
              </span>
            </span>
            <span className="text-muted-foreground">
              {t('gpu.diagnosis.summary.workloadsAffected')}{' '}
              <span className="font-medium text-foreground tabular-nums">
                {summary.workloadsAffected}
              </span>
            </span>
            <span className="text-muted-foreground">
              {t('gpu.diagnosis.summary.gpusFree')}{' '}
              <span className="font-medium text-foreground tabular-nums">
                {t('gpu.diagnosis.summary.gpusFreeValue', {
                  free: summary.freeGpus,
                  total: summary.totalGpus,
                })}
              </span>
            </span>
          </div>
        ) : null}
      </CardHeader>

      <CardContent className="space-y-3">
        {loading && !report ? (
          <div className="space-y-2">
            {[0, 1, 2].map((row) => (
              <div
                key={row}
                className="h-16 animate-pulse rounded-md border bg-muted/30"
              />
            ))}
            <p className="text-xs text-muted-foreground">
              {t('gpu.diagnosis.loading')}
            </p>
          </div>
        ) : error ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2.5 text-xs">
            <span className="flex items-center gap-2">
              <IconAlertTriangle className="h-4 w-4 text-destructive" />
              {t('gpu.diagnosis.error', { message: error })}
            </span>
            <Button variant="outline" size="sm" onClick={onRetry}>
              {t('gpu.diagnosis.retry')}
            </Button>
          </div>
        ) : (
          <>
            {(report?.notes ?? []).length > 0 ? (
              <div className="rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs">
                <p className="font-medium text-amber-600">
                  {t('gpu.diagnosis.notes')}
                </p>
                <ul className="mt-1 list-disc space-y-0.5 pl-4 font-mono text-[11px] text-muted-foreground">
                  {report?.notes?.map((note) => (
                    <li key={note} className="break-words">
                      {note}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}

            {findings.length === 0 ? (
              <div className="flex flex-col items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/5 px-4 py-8 text-center">
                <IconCircleCheck className="h-8 w-8 text-emerald-600" />
                <p className="text-sm font-medium">
                  {t('gpu.diagnosis.empty.title')}
                </p>
                <p className="max-w-lg text-xs text-muted-foreground">
                  {t('gpu.diagnosis.empty.description', {
                    nodes: summary?.nodes ?? 0,
                    gpus: summary?.totalGpus ?? 0,
                  })}
                </p>
              </div>
            ) : (
              <>
                <div className="flex flex-wrap items-center gap-2">
                  <div className="flex flex-wrap items-center gap-1">
                    {SEVERITIES.map((item) => (
                      <button
                        key={item}
                        type="button"
                        aria-pressed={severity === item}
                        className={`rounded-md border px-2 py-1 text-[11px] transition-colors ${filterButtonTone(
                          severity === item
                        )}`}
                        onClick={() => changeFilter(() => setSeverity(item))}
                      >
                        {t(`gpu.diagnosis.severities.${item}`)}
                        <span className="ml-1 text-muted-foreground tabular-nums">
                          {severityCounts[item]}
                        </span>
                      </button>
                    ))}
                  </div>
                  <span className="hidden h-4 w-px bg-border sm:block" />
                  <div className="flex flex-wrap items-center gap-1">
                    {CATEGORIES.map((item) => (
                      <button
                        key={item}
                        type="button"
                        aria-pressed={category === item}
                        className={`rounded-md border px-2 py-1 text-[11px] transition-colors ${filterButtonTone(
                          category === item
                        )}`}
                        onClick={() => changeFilter(() => setCategory(item))}
                      >
                        {item === 'all'
                          ? t('gpu.diagnosis.filters.all')
                          : t(`gpu.diagnosis.categories.${item}`)}
                        <span className="ml-1 text-muted-foreground tabular-nums">
                          {item === 'all'
                            ? findings.length
                            : (categoryCounts[item] ?? 0)}
                        </span>
                      </button>
                    ))}
                  </div>
                  <div className="relative ml-auto w-full sm:w-64">
                    <IconSearch className="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                    <Input
                      value={query}
                      onChange={(event) =>
                        changeFilter(() => setQuery(event.target.value))
                      }
                      placeholder={t('gpu.diagnosis.filters.searchPlaceholder')}
                      className="h-7 pl-7 text-xs"
                    />
                  </div>
                </div>

                {filtered.length === 0 ? (
                  <div className="flex flex-col items-center gap-2 rounded-md border border-dashed px-4 py-8 text-center text-xs text-muted-foreground">
                    <span>{t('gpu.diagnosis.filters.noMatch')}</span>
                    {filtersActive ? (
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={resetFilters}
                      >
                        {t('gpu.diagnosis.filters.reset')}
                      </Button>
                    ) : null}
                  </div>
                ) : (
                  <>
                    <div className="space-y-2">
                      {visible.map((finding, index) => {
                        const open =
                          overrides[finding.id] ??
                          (finding.severity === 'critical' && index < 2)
                        return (
                          <FindingRow
                            key={finding.id}
                            finding={finding}
                            open={open}
                            onToggle={() =>
                              setOverrides((current) => ({
                                ...current,
                                [finding.id]: !open,
                              }))
                            }
                            onOpenPlan={setPlanFinding}
                          />
                        )
                      })}
                    </div>
                    {filtered.length > visible.length ? (
                      <div className="flex justify-center pt-1">
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => setLimit((value) => value + PAGE_SIZE)}
                        >
                          {t('gpu.diagnosis.showMore', {
                            count: filtered.length - visible.length,
                          })}
                        </Button>
                      </div>
                    ) : null}
                  </>
                )}
              </>
            )}
          </>
        )}
      </CardContent>

      <Dialog
        open={!!planFinding}
        onOpenChange={(open) => {
          if (!open) setPlanFinding(null)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('gpu.diagnosis.plan.dialogTitle')}</DialogTitle>
            <DialogDescription>
              {planFinding?.suggestedPlan?.summary ||
                planFinding?.suggestedPlan?.title ||
                ''}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-1.5">
            <p className="text-[11px] font-medium text-muted-foreground">
              {t('gpu.diagnosis.plan.stepsTitle')}
            </p>
            <ol className="space-y-1 text-xs">
              {(planFinding?.suggestedPlan?.steps ?? []).map((step, index) => (
                <li
                  key={`${step.toolName}-${index}`}
                  className="flex items-start gap-2 rounded-md bg-muted/20 px-2 py-1.5"
                >
                  <span className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-muted text-[10px] text-muted-foreground tabular-nums">
                    {index + 1}
                  </span>
                  <div className="min-w-0">
                    <p className="break-words">
                      {step.description || step.toolName}
                    </p>
                    <p className="mt-0.5 font-mono text-[10px] text-muted-foreground">
                      {step.toolName}
                      {step.args?.kind ? ` · ${step.args.kind}` : ''}
                      {step.args?.name ? ` · ${step.args.name}` : ''}
                      {step.args?.namespace ? ` · ${step.args.namespace}` : ''}
                    </p>
                  </div>
                </li>
              ))}
            </ol>
            {cluster ? (
              <p className="text-[11px] text-muted-foreground">
                {t('gpu.diagnosis.plan.clusterNote', { cluster })}
              </p>
            ) : null}
          </div>

          <DialogFooter>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPlanFinding(null)}
              disabled={createPlanMutation.isPending}
            >
              {t('gpu.diagnosis.plan.cancel')}
            </Button>
            <Button
              size="sm"
              onClick={() => {
                if (planFinding) createPlanMutation.mutate(planFinding)
              }}
              disabled={createPlanMutation.isPending}
            >
              <IconWand className="h-3.5 w-3.5" />
              {createPlanMutation.isPending
                ? t('gpu.diagnosis.plan.creating')
                : t('gpu.diagnosis.plan.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
