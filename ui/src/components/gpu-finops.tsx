import { useState } from 'react'
import { useAuth } from '@/contexts/auth-context'
import {
  IconAlertTriangle,
  IconDownload,
  IconRefresh,
  IconWand,
} from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { createChangePlan } from '@/lib/api/changeplans'
import {
  DEFAULT_FINOPS_UTIL_THRESHOLD,
  DEFAULT_FINOPS_WINDOW,
  exportGPUFinOps,
  FINOPS_CURRENCIES,
  FINOPS_WINDOWS,
  formatFinOpsMoney,
  withClusterArg,
  type FinOpsCurrency,
  type FinOpsReport,
  type FinOpsWindow,
  type GPUWasteCandidate,
} from '@/lib/api/gpu'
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

import {
  ComputeKpis,
  CostKpis,
  DegradedBanner,
  SummaryChips,
} from './gpu-finops/finops-summary'
import { NamespaceTable, TeamTable } from './gpu-finops/finops-tables'
import { filterButtonTone } from './gpu-finops/finops-utils'
import {
  InferenceSection,
  SkewSection,
  WasteSection,
} from './gpu-finops/finops-waste-skew'

export function GpuFinops({
  report,
  loading,
  error,
  onRetry,
  cluster,
  window = DEFAULT_FINOPS_WINDOW,
  onWindowChange,
  utilThreshold = DEFAULT_FINOPS_UTIL_THRESHOLD,
  onUtilThresholdChange,
  currency,
  onCurrencyChange,
  hourlyRate,
  onHourlyRateChange,
}: {
  report?: FinOpsReport
  loading: boolean
  error?: string
  onRetry: () => void
  /** Selected cluster; steers the export filename and change-plan steps. */
  cluster: string
  window: FinOpsWindow
  onWindowChange: (value: FinOpsWindow) => void
  utilThreshold: number
  onUtilThresholdChange: (value: number) => void
  currency: FinOpsCurrency
  onCurrencyChange: (value: FinOpsCurrency) => void
  /** Single-card hourly rate override; 0 (or empty) mixes per-model rates. */
  hourlyRate: number
  onHourlyRateChange: (value: number) => void
}) {
  const { t } = useTranslation()
  const { capabilities } = useAuth()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  // Draft threshold commits on release so dragging the slider does not spam
  // the /gpu/finops query.
  const [draftThreshold, setDraftThreshold] = useState(utilThreshold)
  // The rate input commits on blur/Enter for the same reason.
  const [draftRate, setDraftRate] = useState(
    hourlyRate > 0 ? String(hourlyRate) : ''
  )
  const [releaseCandidate, setReleaseCandidate] =
    useState<GPUWasteCandidate | null>(null)
  const notes = report?.notes ?? []
  // Money fields show only when both the global admin switch (bootstrap
  // capabilities) and the backend report (costEnabled) allow them.
  const showCost =
    (capabilities?.finopsCostDisplayEnabled ?? true) &&
    (report?.costEnabled ?? true)

  const exportMutation = useMutation({
    mutationFn: (format: 'csv' | 'json') =>
      exportGPUFinOps(format, {
        cluster,
        window,
        utilThreshold,
        currency,
        hourlyRate,
      }),
    onError: (mutationError) => {
      toast.error(
        t('gpu.finops.export.failed', {
          message:
            mutationError instanceof Error
              ? mutationError.message
              : String(mutationError),
        })
      )
    },
  })

  const createPlanMutation = useMutation({
    mutationFn: async (candidate: GPUWasteCandidate) => {
      const suggested = candidate.suggestedPlan
      if (!suggested) {
        throw new Error('waste candidate has no suggested plan')
      }
      return createChangePlan({
        description: [suggested.title, suggested.summary]
          .filter(Boolean)
          .join(' — '),
        steps: withClusterArg(suggested.steps, cluster),
      })
    },
    onSuccess: (plan) => {
      setReleaseCandidate(null)
      queryClient.invalidateQueries({ queryKey: ['change-plans'] })
      toast.success(t('gpu.finops.waste.release.created', { id: plan.id }))
      navigate(`/change-plans?planId=${plan.id}`)
    },
    onError: (mutationError) => {
      toast.error(
        t('gpu.finops.waste.release.failed', {
          message:
            mutationError instanceof Error
              ? mutationError.message
              : String(mutationError),
        })
      )
    },
  })

  const commitRate = () => {
    const parsed = Number(draftRate)
    onHourlyRateChange(Number.isFinite(parsed) && parsed > 0 ? parsed : 0)
  }

  return (
    <Card>
      <CardHeader className="gap-2 pb-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="text-sm">{t('gpu.finops.title')}</CardTitle>
            <p className="mt-1 max-w-3xl text-xs text-muted-foreground">
              {t('gpu.finops.description')}
            </p>
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              variant="outline"
              size="sm"
              className="h-7 px-2"
              onClick={() => exportMutation.mutate('csv')}
              disabled={exportMutation.isPending || !cluster}
            >
              <IconDownload className="h-3.5 w-3.5" />
              {t('gpu.finops.export.csv')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-7 px-2"
              onClick={() => exportMutation.mutate('json')}
              disabled={exportMutation.isPending || !cluster}
            >
              <IconDownload className="h-3.5 w-3.5" />
              {t('gpu.finops.export.json')}
            </Button>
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
              {t('gpu.finops.retry')}
            </Button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <div className="flex items-center gap-1">
            <span className="mr-1 text-[11px] text-muted-foreground">
              {t('gpu.finops.windowLabel')}
            </span>
            {FINOPS_WINDOWS.map((value) => (
              <button
                key={value}
                type="button"
                aria-pressed={window === value}
                className={`rounded-md border px-2 py-1 font-mono text-[11px] transition-colors ${filterButtonTone(window === value)}`}
                onClick={() => onWindowChange(value)}
              >
                {value}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[11px] text-muted-foreground">
              {t('gpu.finops.thresholdLabel')}
            </span>
            <input
              type="range"
              min={0}
              max={50}
              step={5}
              value={draftThreshold}
              aria-label={t('gpu.finops.thresholdLabel')}
              className="h-1.5 w-32 cursor-pointer accent-primary"
              onChange={(event) =>
                setDraftThreshold(Number(event.target.value))
              }
              onPointerUp={() => onUtilThresholdChange(draftThreshold)}
              onKeyUp={() => onUtilThresholdChange(draftThreshold)}
              onBlur={() => onUtilThresholdChange(draftThreshold)}
            />
            <span className="font-mono text-[11px] tabular-nums">
              {draftThreshold}%
            </span>
          </div>
          {showCost ? (
            <div className="flex items-center gap-1">
              <span className="mr-1 text-[11px] text-muted-foreground">
                {t('gpu.finops.currencyLabel')}
              </span>
              {FINOPS_CURRENCIES.map((value) => (
                <button
                  key={value}
                  type="button"
                  aria-pressed={currency === value}
                  className={`rounded-md border px-2 py-1 font-mono text-[11px] transition-colors ${filterButtonTone(currency === value)}`}
                  onClick={() => onCurrencyChange(value)}
                >
                  {value}
                </button>
              ))}
            </div>
          ) : null}
          {showCost ? (
            <div className="flex items-center gap-2">
              <label
                htmlFor="finops-hourly-rate"
                className="text-[11px] text-muted-foreground"
              >
                {t('gpu.finops.rateLabel')}
              </label>
              <Input
                id="finops-hourly-rate"
                type="number"
                min={0}
                step={0.05}
                inputMode="decimal"
                value={draftRate}
                placeholder={t('gpu.finops.ratePlaceholder')}
                aria-label={t('gpu.finops.rateLabel')}
                title={t('gpu.finops.rateHint')}
                className="h-7 w-28 text-xs tabular-nums"
                onChange={(event) => setDraftRate(event.target.value)}
                onBlur={commitRate}
                onKeyUp={(event) => {
                  if (event.key === 'Enter') commitRate()
                }}
              />
            </div>
          ) : null}
        </div>

        {report ? <SummaryChips report={report} /> : null}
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
          </div>
        ) : error ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2.5 text-xs">
            <span className="flex items-center gap-2">
              <IconAlertTriangle className="h-4 w-4 text-destructive" />
              {t('gpu.finops.error', { message: error })}
            </span>
            <Button variant="outline" size="sm" onClick={onRetry}>
              {t('gpu.finops.retry')}
            </Button>
          </div>
        ) : report ? (
          <>
            {!report.dcgmAvailable ? (
              <DegradedBanner reason={report.degradedReason} />
            ) : null}

            {notes.length > 0 ? (
              <div className="rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-xs">
                <p className="font-medium text-amber-600">
                  {t('gpu.finops.notes')}
                </p>
                <ul className="mt-1 list-disc space-y-0.5 pl-4 font-mono text-[11px] text-muted-foreground">
                  {notes.map((note) => (
                    <li key={note} className="break-words">
                      {note}
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}

            {showCost ? (
              <CostKpis report={report} />
            ) : (
              <ComputeKpis report={report} />
            )}

            <div className="space-y-2">
              <p className="text-xs font-medium">
                {t('gpu.finops.namespaces.title')}
              </p>
              <NamespaceTable report={report} showCost={showCost} />
            </div>

            <div className="space-y-2">
              <p className="text-xs font-medium">
                {t('gpu.finops.teams.title')}
              </p>
              <p className="text-xs text-muted-foreground">
                {t('gpu.finops.teams.description')}
              </p>
              <TeamTable report={report} showCost={showCost} />
            </div>

            <div className="grid gap-3 xl:grid-cols-2">
              <WasteSection
                report={report}
                showCost={showCost}
                onRelease={setReleaseCandidate}
              />
              <div className="space-y-3">
                <SkewSection report={report} showCost={showCost} />
                <InferenceSection report={report} />
              </div>
            </div>
          </>
        ) : null}
      </CardContent>

      <Dialog
        open={!!releaseCandidate}
        onOpenChange={(open) => {
          if (!open) setReleaseCandidate(null)
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {t('gpu.finops.waste.release.dialogTitle')}
            </DialogTitle>
            <DialogDescription>
              {releaseCandidate?.suggestedPlan?.summary ||
                releaseCandidate?.suggestedPlan?.title ||
                ''}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
              <span className="text-muted-foreground">
                {t('gpu.finops.waste.release.target')}
              </span>
              <span className="font-mono">
                {releaseCandidate?.card.namespace
                  ? `${releaseCandidate.card.namespace}/`
                  : ''}
                {releaseCandidate?.card.pod || '—'}
              </span>
              {showCost &&
              releaseCandidate &&
              releaseCandidate.estimatedMonthlyWaste > 0 ? (
                <span className="font-medium text-amber-600 tabular-nums">
                  {t('gpu.finops.waste.release.saving', {
                    amount: formatFinOpsMoney(
                      releaseCandidate.estimatedMonthlyWaste,
                      report?.summary.currency ?? 'USD'
                    ),
                  })}
                </span>
              ) : null}
            </div>

            <p className="pt-1 text-[11px] font-medium text-muted-foreground">
              {t('gpu.finops.waste.release.stepsTitle')}
            </p>
            <ol className="space-y-1 text-xs">
              {(releaseCandidate?.suggestedPlan?.steps ?? []).map(
                (step, index) => (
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
                        {step.args?.namespace
                          ? ` · ${step.args.namespace}`
                          : ''}
                      </p>
                    </div>
                  </li>
                )
              )}
            </ol>
            {cluster ? (
              <p className="text-[11px] text-muted-foreground">
                {t('gpu.finops.waste.release.clusterNote', { cluster })}
              </p>
            ) : null}
          </div>

          <DialogFooter>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setReleaseCandidate(null)}
              disabled={createPlanMutation.isPending}
            >
              {t('common.actions.cancel')}
            </Button>
            <Button
              size="sm"
              onClick={() => {
                if (releaseCandidate)
                  createPlanMutation.mutate(releaseCandidate)
              }}
              disabled={createPlanMutation.isPending}
            >
              <IconWand className="h-3.5 w-3.5" />
              {createPlanMutation.isPending
                ? t('gpu.finops.waste.release.creating')
                : t('gpu.finops.waste.release.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
