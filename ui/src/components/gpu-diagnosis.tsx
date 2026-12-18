import { useMemo, useState } from 'react'
import {
  IconActivity,
  IconAlertTriangle,
  IconCircleCheck,
  IconRefresh,
  IconSearch,
  IconWand,
} from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { createChangePlan } from '@/lib/api/changeplans'
import { withClusterArg } from '@/lib/api/gpu'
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

import { FindingRow } from './gpu-diagnosis/diagnosis-finding-row'
import {
  CATEGORIES,
  PAGE_SIZE,
  SEVERITIES,
  severityText,
  type CategoryFilter,
  type DiagnosisFinding,
  type DiagnosisReport,
  type SeverityFilter,
} from './gpu-diagnosis/diagnosis-types'

export type {
  DiagnosisEvidence,
  DiagnosisFinding,
  DiagnosisReport,
  DiagnosisWorkloadRef,
} from './gpu-diagnosis/diagnosis-types'

const filterButtonTone = (active: boolean) =>
  active
    ? 'border-primary bg-primary/10 text-foreground'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'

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
