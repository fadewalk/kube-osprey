import {
  IconBox,
  IconNetwork,
  IconServer,
  IconStack2,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import type { ClusterOverviewSummary } from '@/lib/api'

function Metric({
  icon: Icon,
  label,
  value,
  warn,
}: {
  icon: typeof IconServer
  label: string
  value?: string
  warn?: boolean
}) {
  return (
    <div className="flex items-center gap-1.5">
      <Icon className="text-muted-foreground/60 size-3.5 shrink-0" />
      <span className="text-muted-foreground truncate">{label}</span>
      <span
        className={`ml-auto font-mono tabular-nums ${warn ? 'text-amber-600' : ''}`}
      >
        {value ?? '—'}
      </span>
    </div>
  )
}

/**
 * The four scale numbers every cluster view shows. Undefined summary renders as
 * em dashes so card heights stay stable while the aggregation is in flight.
 */
export function ClusterScaleGrid({
  summary,
  className,
}: {
  summary?: ClusterOverviewSummary
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <div
      className={`bg-muted/30 grid grid-cols-2 gap-x-4 gap-y-1 rounded-lg border px-2.5 py-2 text-xs ${className ?? ''}`}
    >
      <Metric
        icon={IconServer}
        label={t('nav.nodes', 'Nodes')}
        value={
          summary ? `${summary.readyNodes}/${summary.totalNodes}` : undefined
        }
        warn={!!summary && summary.readyNodes < summary.totalNodes}
      />
      <Metric
        icon={IconBox}
        label={t('nav.pods', 'Pods')}
        value={
          summary ? `${summary.runningPods}/${summary.totalPods}` : undefined
        }
        warn={!!summary && summary.runningPods < summary.totalPods}
      />
      <Metric
        icon={IconStack2}
        label={t('nav.namespaces', 'Namespaces')}
        value={summary ? String(summary.totalNamespaces) : undefined}
      />
      <Metric
        icon={IconNetwork}
        label={t('nav.services', 'Services')}
        value={summary ? String(summary.totalServices) : undefined}
      />
    </div>
  )
}
