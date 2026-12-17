import { useMemo, useState } from 'react'
import {
  IconAlertTriangle,
  IconArrowRight,
  IconSearch,
  IconServer,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import {
  useClusterOverview,
  useCrossClusterWorkloads,
  type ClusterOverviewSummary,
  type CrossClusterWorkload,
} from '@/lib/api'
import { setCurrentCluster } from '@/lib/current-cluster'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ClusterScaleGrid } from '@/components/settings/cluster-scale'

type ClusterHealth = 'healthy' | 'degraded' | 'unreachable'

const REASON_KEYS: Record<string, string> = {
  ClusterReady: 'multiCluster.reason.clusterReady',
  NodesNotReady: 'multiCluster.reason.nodesNotReady',
  NoNodes: 'multiCluster.reason.noNodes',
  ClusterUnreachable: 'multiCluster.reason.clusterUnreachable',
  ClusterAgentWaiting: 'multiCluster.reason.clusterAgentWaiting',
  ListFailed: 'multiCluster.reason.listFailed',
}

function clusterHealth(cluster: ClusterOverviewSummary): ClusterHealth {
  const condition = cluster.condition
  if (!condition) {
    // Older backends only send status; keep the page usable against them.
    return cluster.status === 'ok' ? 'healthy' : 'unreachable'
  }
  if (condition.status === 'True') {
    return 'healthy'
  }
  if (condition.reason === 'NodesNotReady' || condition.reason === 'NoNodes') {
    return 'degraded'
  }
  return 'unreachable'
}

const HEALTH_DOT: Record<ClusterHealth, string> = {
  healthy: 'bg-emerald-500 ring-emerald-500/15',
  degraded: 'bg-amber-500 ring-amber-500/15',
  unreachable: 'bg-red-500 ring-red-500/15',
}

const HEALTH_TEXT: Record<ClusterHealth, string> = {
  healthy: 'text-emerald-600 dark:text-emerald-400',
  degraded: 'text-amber-600 dark:text-amber-400',
  unreachable: 'text-red-600 dark:text-red-400',
}

interface Elapsed {
  n: number
  unit: 'min' | 'hour' | 'day'
}

function elapsedSince(iso?: string): Elapsed | null {
  if (!iso) {
    return null
  }
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) {
    return null
  }
  const minutes = Math.floor((Date.now() - ts) / 60000)
  if (minutes < 1) {
    return null
  }
  if (minutes < 60) {
    return { n: minutes, unit: 'min' }
  }
  const hours = Math.floor(minutes / 60)
  if (hours < 24) {
    return { n: hours, unit: 'hour' }
  }
  return { n: Math.floor(hours / 24), unit: 'day' }
}

export function MultiClusterOverviewPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()

  const { data, isLoading, isError, error } = useClusterOverview()

  const counts = useMemo(() => {
    const result: Record<ClusterHealth, number> = {
      healthy: 0,
      degraded: 0,
      unreachable: 0,
    }
    for (const cluster of data ?? []) {
      result[clusterHealth(cluster)] += 1
    }
    return result
  }, [data])

  const openCluster = (name: string) => {
    setCurrentCluster(name)
    navigate('/')
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">
          {t('nav.multiCluster', 'Clusters')}
        </h1>
        <p className="text-muted-foreground mt-1 text-sm">
          {t(
            'multiCluster.description',
            'Aggregated scale and reachability for every cluster you can access. Numbers refresh every minute.'
          )}
        </p>
        {data && data.length > 0 && (
          <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
            <HealthCount
              tone="healthy"
              label={t('multiCluster.health.healthy', 'Ready')}
              count={counts.healthy}
            />
            <HealthCount
              tone="degraded"
              label={t('multiCluster.health.degraded', 'Degraded')}
              count={counts.degraded}
            />
            <HealthCount
              tone="unreachable"
              label={t('multiCluster.health.unreachable', 'Unreachable')}
              count={counts.unreachable}
            />
          </div>
        )}
      </div>

      {isLoading && (
        <div className="text-muted-foreground py-16 text-center text-sm">
          <div className="border-primary mx-auto mb-4 size-8 animate-spin rounded-full border-2 border-b-transparent" />
          {t('common.messages.loading', 'Loading...')}
        </div>
      )}

      {isError && (
        <p role="alert" className="text-destructive text-sm">
          {(error as Error)?.message}
        </p>
      )}

      {data && data.length === 0 && (
        <div className="text-muted-foreground py-16 text-center">
          <IconServer className="mx-auto mb-4 h-12 w-12 opacity-50" />
          <p>{t('multiCluster.empty', 'No accessible clusters yet.')}</p>
        </div>
      )}

      {data && data.length > 0 && (
        <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
          {data.map((cluster) => {
            const health = clusterHealth(cluster)
            const condition = cluster.condition
            const reasonKey = condition
              ? REASON_KEYS[condition.reason]
              : undefined
            const reasonLabel = reasonKey
              ? t(reasonKey, { defaultValue: condition?.reason })
              : condition?.reason

            let detail: string | undefined
            if (condition?.reason === 'NodesNotReady') {
              detail = t('multiCluster.nodesNotReady', {
                n: cluster.totalNodes - cluster.readyNodes,
                total: cluster.totalNodes,
                defaultValue: '{{n}} of {{total}} nodes not ready',
              })
            } else if (condition?.reason === 'NoNodes') {
              detail = t(
                'multiCluster.noNodes',
                'Cluster has no registered nodes'
              )
            } else if (health !== 'healthy') {
              detail = condition?.message || cluster.error
            }
            const elapsed =
              health === 'healthy'
                ? null
                : elapsedSince(condition?.lastTransitionTime)

            return (
              <div
                key={cluster.name}
                className="bg-card flex flex-col rounded-xl border p-4 transition-colors hover:border-foreground/20"
              >
                <div className="flex items-start justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-2">
                    <span
                      aria-hidden
                      className={`size-2 shrink-0 rounded-full ring-4 ${HEALTH_DOT[health]}`}
                    />
                    <span
                      className={`truncate text-xs font-medium ${HEALTH_TEXT[health]}`}
                    >
                      {t(`multiCluster.health.${health}`, health)}
                    </span>
                    {elapsed && (
                      <span className="text-muted-foreground shrink-0 text-[11px]">
                        {t('multiCluster.since', {
                          duration: t(`multiCluster.duration.${elapsed.unit}`, {
                            n: elapsed.n,
                          }),
                          defaultValue: 'for {{duration}}',
                        })}
                      </span>
                    )}
                  </span>
                  {cluster.version && (
                    <Badge
                      variant="outline"
                      className="text-muted-foreground shrink-0 font-mono text-xs"
                    >
                      {cluster.version}
                    </Badge>
                  )}
                </div>

                <div className="mt-3 min-w-0">
                  <h2 className="truncate text-lg leading-tight font-semibold">
                    {cluster.name}
                  </h2>
                  {health === 'healthy' ? (
                    <p className="text-muted-foreground mt-1 text-xs">
                      {reasonLabel ??
                        t(
                          'multiCluster.reason.clusterReady',
                          'All nodes ready'
                        )}
                    </p>
                  ) : (
                    <div
                      className={`mt-1 flex items-start gap-1 text-xs ${HEALTH_TEXT[health]}`}
                    >
                      <IconAlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                      <span className="min-w-0">
                        {reasonLabel && <span>{reasonLabel}</span>}
                        {detail && (
                          <span
                            className="block truncate opacity-80"
                            title={detail}
                          >
                            {detail}
                          </span>
                        )}
                      </span>
                    </div>
                  )}
                </div>

                <ClusterScaleGrid summary={cluster} className="mt-3" />

                <div className="mt-4 border-t pt-3">
                  <Button
                    variant="outline"
                    size="sm"
                    className="w-full gap-1.5"
                    onClick={() => openCluster(cluster.name)}
                  >
                    {t('multiCluster.openCluster', 'Open cluster')}
                    <IconArrowRight className="size-3.5" />
                  </Button>
                </div>
              </div>
            )
          })}
        </div>
      )}

      <CrossClusterWorkloadsSection />
    </div>
  )
}

function HealthCount({
  tone,
  label,
  count,
}: {
  tone: ClusterHealth
  label: string
  count: number
}) {
  if (count === 0) {
    return null
  }
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border border-current/20 px-2 py-0.5 font-medium ${HEALTH_TEXT[tone]}`}
    >
      <span
        aria-hidden
        className={`size-1.5 rounded-full ${HEALTH_DOT[tone]}`}
      />
      {label} {count}
    </span>
  )
}

const WORKLOAD_RESOURCE_PATH: Record<string, string> = {
  Deployment: 'deployments',
  StatefulSet: 'statefulsets',
  DaemonSet: 'daemonsets',
}

function workloadChipClass(status: string): string {
  if (status === 'healthy') {
    return 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
  }
  if (status === 'progressing') {
    return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400'
  }
  return 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400'
}

function CrossClusterWorkloadsSection() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { data, isLoading, isError } = useCrossClusterWorkloads()
  const [filter, setFilter] = useState('')

  const workloads = useMemo(() => data?.workloads ?? [], [data])
  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) {
      return workloads
    }
    return workloads.filter((workload) =>
      `${workload.namespace}/${workload.name} ${workload.kind}`
        .toLowerCase()
        .includes(q)
    )
  }, [filter, workloads])

  const maxRows = 100
  const rows = filtered.slice(0, maxRows)
  const failedClusters = (data?.clusters ?? []).filter((c) => c.error)

  const openWorkload = (workload: CrossClusterWorkload, cluster: string) => {
    setCurrentCluster(cluster)
    const resource = WORKLOAD_RESOURCE_PATH[workload.kind] ?? 'deployments'
    navigate(`/${resource}/${workload.namespace}/${workload.name}`)
  }

  return (
    <Card className="mt-2">
      <CardHeader className="pb-2">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <CardTitle className="text-sm">
              {t(
                'multiCluster.workloads.title',
                'Cross-cluster workload distribution'
              )}
            </CardTitle>
            <p className="text-muted-foreground mt-1 text-xs">
              {t(
                'multiCluster.workloads.description',
                'Ready/desired replicas for the same Deployment, StatefulSet or DaemonSet across clusters. Click a cluster chip to open it there.'
              )}
            </p>
          </div>
          <div className="relative w-64">
            <IconSearch className="text-muted-foreground pointer-events-none absolute top-2 left-2.5 size-3.5" />
            <Input
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
              placeholder={t(
                'multiCluster.workloads.filter',
                'Filter by name / namespace'
              )}
              className="h-8 pl-8 text-xs"
            />
          </div>
        </div>
      </CardHeader>
      <CardContent>
        {isLoading && (
          <p className="text-muted-foreground py-4 text-xs">
            {t('multiCluster.workloads.loading', 'Loading...')}
          </p>
        )}
        {isError && (
          <p className="text-destructive py-4 text-xs">
            {t(
              'multiCluster.workloads.error',
              'Failed to load cross-cluster workloads.'
            )}
          </p>
        )}
        {failedClusters.length > 0 && (
          <p className="mb-3 text-xs text-amber-600 dark:text-amber-400">
            {t('multiCluster.workloads.partial', {
              n: failedClusters.length,
              clusters: failedClusters.map((c) => c.name).join(', '),
              defaultValue: '{{n}} cluster(s) did not respond: {{clusters}}',
            })}
          </p>
        )}
        {!isLoading && !isError && workloads.length === 0 && (
          <p className="text-muted-foreground py-4 text-xs">
            {t('multiCluster.workloads.empty', 'No workloads to aggregate.')}
          </p>
        )}
        {!isLoading &&
          !isError &&
          workloads.length > 0 &&
          rows.length === 0 && (
            <p className="text-muted-foreground py-4 text-xs">
              {t('multiCluster.workloads.noMatch', 'No matching workloads.')}
            </p>
          )}
        {rows.length > 0 && (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-64">
                  {t('multiCluster.workloads.workload', 'Workload')}
                </TableHead>
                <TableHead>
                  {t(
                    'multiCluster.workloads.distribution',
                    'Clusters (ready/desired)'
                  )}
                </TableHead>
                <TableHead className="w-24 text-right">
                  {t('multiCluster.workloads.total', 'Total')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((workload) => (
                <TableRow
                  key={`${workload.kind}/${workload.namespace}/${workload.name}`}
                >
                  <TableCell className="text-xs">
                    <div className="font-mono font-medium">{workload.name}</div>
                    <div className="text-muted-foreground text-[11px]">
                      {workload.namespace} · {workload.kind}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1.5">
                      {workload.clusters.map((entry) => (
                        <button
                          key={entry.cluster}
                          type="button"
                          onClick={() => openWorkload(workload, entry.cluster)}
                          title={t('multiCluster.workloads.openInCluster', {
                            cluster: entry.cluster,
                            defaultValue: 'Open in {{cluster}}',
                          })}
                          className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] transition-colors hover:border-foreground/40 ${workloadChipClass(entry.status)}`}
                        >
                          <span className="opacity-70">{entry.cluster}</span>
                          <span className="font-mono tabular-nums">
                            {entry.ready}/{entry.desired}
                          </span>
                        </button>
                      ))}
                    </div>
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">
                    {workload.totalReady}/{workload.totalDesired}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {filtered.length > maxRows && (
          <p className="text-muted-foreground mt-2 text-[11px]">
            {t('multiCluster.workloads.truncated', {
              n: maxRows,
              defaultValue: 'Showing first {{n}} rows; refine the filter.',
            })}
          </p>
        )}
      </CardContent>
    </Card>
  )
}
