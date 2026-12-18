import { useTranslation } from 'react-i18next'

import {
  formatFinOpsMoney,
  type FinOpsReport,
  type TeamGPUAllocation,
} from '@/lib/api/gpu'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import { formatPercent } from './finops-utils'

export function NamespaceTable({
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

export function TeamTable({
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
