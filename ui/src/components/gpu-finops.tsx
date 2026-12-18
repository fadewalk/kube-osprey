import { useState } from 'react'
import { useAuth } from '@/contexts/auth-context'
import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCpu,
  IconDownload,
  IconRefresh,
  IconRobot,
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
  type TeamGPUAllocation,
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

const filterButtonTone = (active: boolean) =>
  active
    ? 'border-primary bg-primary/10 text-foreground'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'

const formatSeconds = (value: number) => `${value.toFixed(1)}s`

const formatPercent = (value: number) => `${value.toFixed(1)}%`

const formatMiB = (value: number) =>
  value >= 1024
    ? `${(value / 1024).toFixed(1)} GiB`
    : `${Math.round(value)} MiB`

const wasteReasonTone = (reason: string) =>
  reason === 'zombie_alloc'
    ? 'border-amber-500/50 text-amber-600'
    : 'border-muted-foreground/40 text-muted-foreground'

function DegradedBanner({ reason }: { reason?: string }) {
  const { t } = useTranslation()
  return (
    <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2.5 text-xs">
      <IconAlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-500" />
      <div className="min-w-0">
        <p className="font-medium text-amber-600">
          {t('gpu.finops.degraded.title')}
        </p>
        <p className="mt-0.5 text-muted-foreground">
          {t('gpu.finops.degraded.body', {
            reason: reason || t('gpu.finops.degraded.defaultReason'),
          })}
        </p>
      </div>
    </div>
  )
}

function SummaryChips({ report }: { report: FinOpsReport }) {
  const { t } = useTranslation()
  const { summary, dcgmAvailable } = report
  const waste =
    summary.idleCandidateGpus + summary.zombieAllocGpus + summary.skewPods
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs">
      <span className="text-muted-foreground">
        {t('gpu.finops.summary.requested', {
          requested: summary.totalRequested,
          total: summary.totalAllocatable,
          pct: formatPercent(summary.requestedPct),
        })}
      </span>
      {dcgmAvailable ? (
        <>
          <span
            className={`flex items-center gap-1 ${
              waste > 0 ? 'font-medium text-amber-600' : 'text-muted-foreground'
            }`}
          >
            <IconCircleCheck
              className={`h-3.5 w-3.5 ${
                waste > 0 ? 'text-amber-500' : 'text-emerald-600'
              }`}
            />
            {t('gpu.finops.summary.waste', {
              idle: summary.idleCandidateGpus,
              zombie: summary.zombieAllocGpus,
              skew: summary.skewPods,
            })}
          </span>
          <span className="text-muted-foreground">
            {t('gpu.finops.summary.threshold', {
              pct: formatPercent(report.utilThresholdPct),
              window: report.window,
            })}
          </span>
        </>
      ) : null}
    </div>
  )
}

function CostKpis({ report }: { report: FinOpsReport }) {
  const { t } = useTranslation()
  const { summary, dcgmAvailable } = report
  const currency = summary.currency
  const tiles = [
    {
      key: 'hourly',
      label: t('gpu.finops.costs.hourly'),
      value: formatFinOpsMoney(summary.estimatedHourlyCost, currency),
      tone: '',
    },
    {
      key: 'monthly',
      label: t('gpu.finops.costs.monthly'),
      value: formatFinOpsMoney(summary.estimatedMonthlyCost, currency),
      tone: '',
    },
  ]
  if (dcgmAvailable) {
    tiles.push({
      key: 'wasted',
      label: t('gpu.finops.costs.wastedMonthly'),
      value: formatFinOpsMoney(summary.estimatedWastedMonthlyCost, currency),
      tone:
        summary.estimatedWastedMonthlyCost > 0
          ? 'border-amber-500/40 bg-amber-500/5'
          : '',
    })
  }
  return (
    <div className="grid gap-3 sm:grid-cols-3">
      {tiles.map((tile) => (
        <div
          key={tile.key}
          className={`rounded-md border px-3 py-2.5 ${tile.tone || 'bg-muted/20'}`}
        >
          <p className="text-[11px] text-muted-foreground">{tile.label}</p>
          <p
            className={`mt-0.5 text-lg font-semibold tabular-nums ${
              tile.key === 'wasted' && summary.estimatedWastedMonthlyCost > 0
                ? 'text-amber-600'
                : ''
            }`}
          >
            {tile.value}
          </p>
          <p className="mt-0.5 text-[10px] text-muted-foreground">
            {t('gpu.finops.costs.hint', { hours: 730 })}
          </p>
        </div>
      ))}
    </div>
  )
}

/** Pure compute KPIs shown instead of the money tiles when cost display is
 * off: requested cards, idle/zombie cards and multi-GPU skewed pods. */
function ComputeKpis({ report }: { report: FinOpsReport }) {
  const { t } = useTranslation()
  const { summary, dcgmAvailable } = report
  const idleZombie = summary.idleCandidateGpus + summary.zombieAllocGpus
  const tiles = [
    {
      key: 'requested',
      label: t('gpu.finops.compute.requested'),
      value: String(summary.totalRequested),
      hint: t('gpu.finops.compute.requestedHint', {
        total: summary.totalAllocatable,
      }),
      tone: '',
      warn: false,
    },
    {
      key: 'idleZombie',
      label: t('gpu.finops.compute.idleZombie'),
      value: dcgmAvailable ? String(idleZombie) : '—',
      hint: t('gpu.finops.compute.idleZombieHint', {
        pct: formatPercent(report.utilThresholdPct),
      }),
      tone:
        dcgmAvailable && idleZombie > 0
          ? 'border-amber-500/40 bg-amber-500/5'
          : '',
      warn: dcgmAvailable && idleZombie > 0,
    },
    {
      key: 'skewPods',
      label: t('gpu.finops.compute.skewPods'),
      value: dcgmAvailable ? String(summary.skewPods) : '—',
      hint: t('gpu.finops.compute.skewPodsHint'),
      tone:
        dcgmAvailable && summary.skewPods > 0
          ? 'border-amber-500/40 bg-amber-500/5'
          : '',
      warn: dcgmAvailable && summary.skewPods > 0,
    },
  ]
  return (
    <div className="grid gap-3 sm:grid-cols-3">
      {tiles.map((tile) => (
        <div
          key={tile.key}
          className={`rounded-md border px-3 py-2.5 ${tile.tone || 'bg-muted/20'}`}
        >
          <p className="text-[11px] text-muted-foreground">{tile.label}</p>
          <p
            className={`mt-0.5 text-lg font-semibold tabular-nums ${
              tile.warn ? 'text-amber-600' : ''
            }`}
          >
            {tile.value}
          </p>
          <p className="mt-0.5 text-[10px] text-muted-foreground">
            {tile.hint}
          </p>
        </div>
      ))}
    </div>
  )
}

function NamespaceTable({
  report,
  showCost,
}: {
  report: FinOpsReport
  showCost: boolean
}) {
  const { t } = useTranslation()
  const namespaces = report.namespaces ?? []
  if (namespaces.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('gpu.finops.namespaces.empty')}
      </p>
    )
  }
  return (
    <div className="overflow-x-auto">
      <Table className="w-full min-w-[920px]">
        <TableHeader>
          <TableRow>
            <TableHead>{t('gpu.finops.namespaces.namespace')}</TableHead>
            <TableHead className="text-right">
              {t('gpu.finops.namespaces.requested')}
            </TableHead>
            <TableHead className="text-right">
              {t('gpu.finops.namespaces.pods')}
            </TableHead>
            <TableHead>{t('gpu.finops.namespaces.share')}</TableHead>
            {showCost ? (
              <>
                <TableHead className="text-right">
                  {t('gpu.finops.namespaces.hourlyCost')}
                </TableHead>
                <TableHead className="text-right">
                  {t('gpu.finops.namespaces.monthlyCost')}
                </TableHead>
              </>
            ) : null}
            <TableHead>{t('gpu.finops.namespaces.nodes')}</TableHead>
            <TableHead>{t('gpu.finops.namespaces.models')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {namespaces.map((entry) => (
            <TableRow key={entry.namespace}>
              <TableCell className="font-mono text-xs">
                {entry.namespace}
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {entry.requestedGpus}
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {entry.pods}
              </TableCell>
              <TableCell>
                <div className="flex items-center gap-2">
                  <div className="h-1.5 w-24 overflow-hidden rounded-full bg-muted">
                    <div
                      className="h-full rounded-full bg-primary/70"
                      style={{ width: `${Math.min(entry.sharePct, 100)}%` }}
                    />
                  </div>
                  <span className="text-xs tabular-nums">
                    {formatPercent(entry.sharePct)}
                  </span>
                </div>
              </TableCell>
              {showCost ? (
                <>
                  <TableCell className="text-right tabular-nums">
                    {formatFinOpsMoney(
                      entry.estimatedHourlyCost,
                      report.summary.currency
                    )}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {formatFinOpsMoney(
                      entry.estimatedMonthlyCost,
                      report.summary.currency
                    )}
                  </TableCell>
                </>
              ) : null}
              <TableCell className="max-w-40 truncate font-mono text-[11px] text-muted-foreground">
                {(entry.nodes ?? []).join(', ') || '—'}
              </TableCell>
              <TableCell className="max-w-40 truncate text-[11px] text-muted-foreground">
                {(entry.models ?? []).join(', ') || '—'}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

function TeamTable({
  report,
  showCost,
}: {
  report: FinOpsReport
  showCost: boolean
}) {
  const { t } = useTranslation()
  const teams: TeamGPUAllocation[] = report.teams ?? []
  if (teams.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('gpu.finops.teams.empty')}
      </p>
    )
  }
  return (
    <div className="overflow-x-auto">
      <Table className="w-full min-w-[920px]">
        <TableHeader>
          <TableRow>
            <TableHead>{t('gpu.finops.teams.team')}</TableHead>
            <TableHead className="text-right">
              {t('gpu.finops.teams.gpus')}
            </TableHead>
            <TableHead className="text-right">
              {t('gpu.finops.teams.pods')}
            </TableHead>
            <TableHead>{t('gpu.finops.teams.share')}</TableHead>
            <TableHead className="text-right">
              {t('gpu.finops.teams.waste')}
            </TableHead>
            {showCost ? (
              <>
                <TableHead className="text-right">
                  {t('gpu.finops.namespaces.hourlyCost')}
                </TableHead>
                <TableHead className="text-right">
                  {t('gpu.finops.namespaces.monthlyCost')}
                </TableHead>
              </>
            ) : null}
            <TableHead>{t('gpu.finops.teams.namespaces')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {teams.map((entry) => (
            <TableRow key={entry.team}>
              <TableCell className="text-xs">
                <span className="font-mono font-medium">{entry.team}</span>
                {entry.team === 'unassigned' ? (
                  <Badge
                    variant="outline"
                    className="ml-2 text-[10px] text-muted-foreground"
                  >
                    {t('gpu.finops.teams.unassigned')}
                  </Badge>
                ) : null}
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {entry.requestedGpus}
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {entry.pods}
              </TableCell>
              <TableCell>
                <div className="flex items-center gap-2">
                  <div className="h-1.5 w-24 overflow-hidden rounded-full bg-muted">
                    <div
                      className="h-full rounded-full bg-primary/70"
                      style={{ width: `${Math.min(entry.sharePct, 100)}%` }}
                    />
                  </div>
                  <span className="text-xs tabular-nums">
                    {formatPercent(entry.sharePct)}
                  </span>
                </div>
              </TableCell>
              <TableCell
                className={`text-right tabular-nums ${
                  entry.wasteGpus > 0 ? 'font-medium text-amber-600' : ''
                }`}
              >
                {entry.wasteGpus}
              </TableCell>
              {showCost ? (
                <>
                  <TableCell className="text-right tabular-nums">
                    {formatFinOpsMoney(
                      entry.estimatedHourlyCost,
                      report.summary.currency
                    )}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {formatFinOpsMoney(
                      entry.estimatedMonthlyCost,
                      report.summary.currency
                    )}
                  </TableCell>
                </>
              ) : null}
              <TableCell className="max-w-48 truncate font-mono text-[11px] text-muted-foreground">
                {(entry.namespaces ?? []).join(', ') || '—'}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

function WasteRow({
  candidate,
  currency,
  showCost,
  onRelease,
}: {
  candidate: GPUWasteCandidate
  currency: string
  showCost: boolean
  onRelease?: (candidate: GPUWasteCandidate) => void
}) {
  const { t } = useTranslation()
  const { card } = candidate
  return (
    <div className="rounded-md border bg-muted/20 px-3 py-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono font-medium">
          {card.node}/{card.gpu}
        </span>
        {card.model ? (
          <span className="text-muted-foreground">{card.model}</span>
        ) : null}
        <Badge
          variant="outline"
          className={`text-[10px] ${wasteReasonTone(candidate.reason)}`}
        >
          {t(`gpu.finops.waste.reasons.${candidate.reason}`, {
            defaultValue: candidate.reason,
          })}
        </Badge>
        {card.pod ? (
          <span className="font-mono text-[11px] text-muted-foreground">
            {card.namespace ? `${card.namespace}/` : ''}
            {card.pod}
          </span>
        ) : null}
        {showCost && candidate.estimatedMonthlyWaste > 0 ? (
          <span className="font-medium text-amber-600 tabular-nums">
            {t('gpu.finops.waste.monthlyWaste', {
              amount: formatFinOpsMoney(
                candidate.estimatedMonthlyWaste,
                currency
              ),
            })}
          </span>
        ) : null}
        {candidate.suggestedPlan && onRelease ? (
          <Button
            variant="outline"
            size="sm"
            className="ml-auto h-6 px-2 text-[11px]"
            onClick={() => onRelease(candidate)}
          >
            <IconWand className="h-3 w-3" />
            {t('gpu.finops.waste.release.button')}
          </Button>
        ) : null}
      </div>
      <div className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
        <span className="tabular-nums">
          {t('gpu.finops.waste.avgUtil', {
            util: formatPercent(card.hasUtilAvg ? card.utilAvg : 0),
          })}
        </span>
        <span className="tabular-nums">
          {t('gpu.finops.waste.memUsed', { mem: formatMiB(card.memUsedMiB) })}
        </span>
      </div>
      <p className="mt-1.5 text-muted-foreground">{candidate.recommendation}</p>
    </div>
  )
}

function WasteSection({
  report,
  showCost,
  onRelease,
}: {
  report: FinOpsReport
  showCost: boolean
  onRelease?: (candidate: GPUWasteCandidate) => void
}) {
  const { t } = useTranslation()
  const candidates = report.wasteCandidates ?? []
  const zombies = candidates.filter((c) => c.reason === 'zombie_alloc')
  const idle = candidates.filter((c) => c.reason !== 'zombie_alloc')
  const currency = report.summary.currency

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconAlertTriangle className="h-4 w-4 text-muted-foreground" />
          {t('gpu.finops.waste.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('gpu.finops.waste.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {!report.dcgmAvailable ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.finops.waste.needDcgm')}
          </p>
        ) : candidates.length === 0 ? (
          <div className="flex items-center gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/5 px-3 py-3 text-xs">
            <IconCircleCheck className="h-4 w-4 text-emerald-600" />
            {t('gpu.finops.waste.empty')}
          </div>
        ) : (
          <>
            {zombies.length > 0 ? (
              <div className="space-y-2">
                <p className="text-xs font-medium">
                  {t('gpu.finops.waste.zombieGroup', { count: zombies.length })}
                </p>
                {zombies.map((candidate) => (
                  <WasteRow
                    key={`${candidate.card.uuid || candidate.card.node}/${candidate.card.gpu}`}
                    candidate={candidate}
                    currency={currency}
                    showCost={showCost}
                    onRelease={onRelease}
                  />
                ))}
              </div>
            ) : null}
            {idle.length > 0 ? (
              <div className="space-y-2">
                <p className="text-xs font-medium">
                  {t('gpu.finops.waste.idleGroup', { count: idle.length })}
                </p>
                {idle.map((candidate) => (
                  <WasteRow
                    key={`${candidate.card.uuid || candidate.card.node}/${candidate.card.gpu}`}
                    candidate={candidate}
                    currency={currency}
                    showCost={showCost}
                    onRelease={onRelease}
                  />
                ))}
              </div>
            ) : null}
          </>
        )}
      </CardContent>
    </Card>
  )
}

function SkewSection({
  report,
  showCost,
}: {
  report: FinOpsReport
  showCost: boolean
}) {
  const { t } = useTranslation()
  const skewPods = report.skewPods ?? []
  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconCpu className="h-4 w-4 text-muted-foreground" />
          {t('gpu.finops.skew.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('gpu.finops.skew.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        {!report.dcgmAvailable ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.finops.waste.needDcgm')}
          </p>
        ) : skewPods.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.finops.skew.empty')}
          </p>
        ) : (
          skewPods.map((skew) => (
            <div
              key={`${skew.namespace}/${skew.pod}`}
              className="rounded-md border bg-muted/20 px-3 py-2.5 text-xs"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono font-medium">
                  {skew.namespace}/{skew.pod}
                </span>
                {skew.workload ? (
                  <Badge variant="outline" className="text-[10px]">
                    {skew.workload.kind}/{skew.workload.name}
                  </Badge>
                ) : null}
                <Badge
                  variant="outline"
                  className="border-amber-500/50 text-[10px] text-amber-600"
                >
                  {t('gpu.finops.skew.cards', {
                    busy: skew.busyCards,
                    idle: skew.idleCards,
                    requested: skew.requestedGpus,
                  })}
                </Badge>
                {showCost && skew.estimatedMonthlyWaste > 0 ? (
                  <span className="font-medium text-amber-600 tabular-nums">
                    {t('gpu.finops.waste.monthlyWaste', {
                      amount: formatFinOpsMoney(
                        skew.estimatedMonthlyWaste,
                        report.summary.currency
                      ),
                    })}
                  </span>
                ) : null}
              </div>
              <div className="mt-2 flex flex-wrap gap-1">
                {(skew.cardUtilsAvg ?? []).map((util, index) => (
                  <span
                    key={index}
                    className={`rounded-sm px-1.5 py-0.5 font-mono text-[10px] tabular-nums ${
                      util > 50
                        ? 'bg-emerald-500/15 text-emerald-600'
                        : util <= 10
                          ? 'bg-amber-500/15 text-amber-600'
                          : 'bg-muted text-muted-foreground'
                    }`}
                    title={t('gpu.finops.skew.cardTitle', {
                      index: index + 1,
                    })}
                  >
                    {formatPercent(util)}
                  </span>
                ))}
              </div>
              {skew.detail ? (
                <p className="mt-1.5 text-muted-foreground">{skew.detail}</p>
              ) : null}
            </div>
          ))
        )}
      </CardContent>
    </Card>
  )
}

function InferenceSection({ report }: { report: FinOpsReport }) {
  const { t } = useTranslation()
  const services = report.inferenceServices ?? []
  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconRobot className="h-4 w-4 text-muted-foreground" />
          {t('gpu.finops.inference.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('gpu.finops.inference.description')}
        </p>
      </CardHeader>
      <CardContent>
        {services.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.finops.inference.empty')}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <Table className="w-full min-w-[760px]">
              <TableHeader>
                <TableRow>
                  <TableHead>{t('gpu.finops.inference.service')}</TableHead>
                  <TableHead>{t('gpu.finops.inference.engine')}</TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.running')}
                  </TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.waiting')}
                  </TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.kvCache')}
                  </TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.ttft')}
                  </TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.tpot')}
                  </TableHead>
                  <TableHead className="text-right">
                    {t('gpu.finops.inference.tps')}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {services.map((svc) => (
                  <TableRow key={`${svc.namespace}/${svc.pod}/${svc.model}`}>
                    <TableCell className="text-xs">
                      <div className="font-mono">
                        {svc.namespace ? `${svc.namespace}/` : ''}
                        {svc.pod}
                      </div>
                      {svc.model ? (
                        <div className="text-[11px] text-muted-foreground">
                          {svc.model}
                        </div>
                      ) : null}
                    </TableCell>
                    <TableCell>
                      {svc.engine ? (
                        <Badge variant="outline" className="text-[10px]">
                          {t(`gpu.finops.inference.engines.${svc.engine}`, {
                            defaultValue: svc.engine,
                          })}
                        </Badge>
                      ) : (
                        '—'
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {svc.runningRequests}
                    </TableCell>
                    <TableCell
                      className={`text-right tabular-nums ${
                        svc.waitingRequests > 0 ? 'text-amber-600' : ''
                      }`}
                    >
                      {svc.waitingRequests}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-1.5">
                        <div className="h-1.5 w-14 overflow-hidden rounded-full bg-muted">
                          <div
                            className={`h-full rounded-full ${
                              svc.kvCacheUsagePct >= 90
                                ? 'bg-destructive'
                                : svc.kvCacheUsagePct >= 70
                                  ? 'bg-amber-500'
                                  : 'bg-emerald-500'
                            }`}
                            style={{
                              width: `${Math.min(svc.kvCacheUsagePct, 100)}%`,
                            }}
                          />
                        </div>
                        <span className="text-xs tabular-nums">
                          {formatPercent(svc.kvCacheUsagePct)}
                        </span>
                      </div>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {svc.hasTTFT ? formatSeconds(svc.ttftSeconds) : '—'}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {svc.hasTPOT ? formatSeconds(svc.tpotSeconds) : '—'}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {`${Math.round(svc.promptThroughputTps)} / ${Math.round(svc.generationThroughputTps)}`}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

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
