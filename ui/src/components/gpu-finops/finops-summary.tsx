import { IconAlertTriangle, IconCircleCheck } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { formatFinOpsMoney, type FinOpsReport } from '@/lib/api/gpu'

import { formatPercent } from './finops-utils'

export function DegradedBanner({ reason }: { reason?: string }) {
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

export function SummaryChips({ report }: { report: FinOpsReport }) {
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

export function CostKpis({ report }: { report: FinOpsReport }) {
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
export function ComputeKpis({ report }: { report: FinOpsReport }) {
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
