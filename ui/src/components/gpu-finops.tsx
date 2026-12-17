import { useState } from 'react'
import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCpu,
  IconRefresh,
  IconRobot,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import {
  DEFAULT_FINOPS_UTIL_THRESHOLD,
  DEFAULT_FINOPS_WINDOW,
  FINOPS_WINDOWS,
  type FinOpsReport,
  type FinOpsWindow,
  type GPUWasteCandidate,
} from '@/lib/api/gpu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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

function NamespaceTable({ report }: { report: FinOpsReport }) {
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
      <Table className="w-full min-w-[720px]">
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

function WasteRow({ candidate }: { candidate: GPUWasteCandidate }) {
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

function WasteSection({ report }: { report: FinOpsReport }) {
  const { t } = useTranslation()
  const candidates = report.wasteCandidates ?? []
  const zombies = candidates.filter((c) => c.reason === 'zombie_alloc')
  const idle = candidates.filter((c) => c.reason !== 'zombie_alloc')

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

function SkewSection({ report }: { report: FinOpsReport }) {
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
  window = DEFAULT_FINOPS_WINDOW,
  onWindowChange,
  utilThreshold = DEFAULT_FINOPS_UTIL_THRESHOLD,
  onUtilThresholdChange,
}: {
  report?: FinOpsReport
  loading: boolean
  error?: string
  onRetry: () => void
  window: FinOpsWindow
  onWindowChange: (value: FinOpsWindow) => void
  utilThreshold: number
  onUtilThresholdChange: (value: number) => void
}) {
  const { t } = useTranslation()
  // Draft threshold commits on release so dragging the slider does not spam
  // the /gpu/finops query.
  const [draftThreshold, setDraftThreshold] = useState(utilThreshold)
  const notes = report?.notes ?? []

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

            <div className="space-y-2">
              <p className="text-xs font-medium">
                {t('gpu.finops.namespaces.title')}
              </p>
              <NamespaceTable report={report} />
            </div>

            <div className="grid gap-3 xl:grid-cols-2">
              <WasteSection report={report} />
              <div className="space-y-3">
                <SkewSection report={report} />
                <InferenceSection report={report} />
              </div>
            </div>
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}
