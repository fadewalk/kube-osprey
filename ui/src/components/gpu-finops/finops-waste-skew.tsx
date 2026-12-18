import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCpu,
  IconRobot,
  IconWand,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import {
  formatFinOpsMoney,
  type FinOpsReport,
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

import {
  formatMiB,
  formatPercent,
  formatSeconds,
  wasteReasonTone,
} from './finops-utils'

export function WasteRow({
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

export function WasteSection({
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

export function SkewSection({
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

export function InferenceSection({ report }: { report: FinOpsReport }) {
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
