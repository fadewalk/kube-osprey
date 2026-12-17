import {
  IconAlertTriangle,
  IconArrowRight,
  IconCpu,
  IconRefresh,
  IconServer2,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import { apiClient } from '@/lib/api-client'
import { setCurrentCluster } from '@/lib/current-cluster'
import { usePageTitle } from '@/hooks/use-page-title'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

interface FleetCluster {
  cluster: string
  version?: string
  status: 'healthy' | 'degraded' | 'unreachable' | string
  error?: string
  notes?: string[]
  nodes: number
  healthyNodes: number
  quarantinedNodes: number
  capacity: number
  allocated: number
  free: number
  pendingGpuJobs: number
  criticalFindings: number
  warningFindings: number
  infoFindings: number
  nodesAffected: number
  workloadsAffected: number
}

interface FleetReport {
  generatedAt: string
  summary: {
    clusters: number
    healthyClusters: number
    degradedClusters: number
    unreachableClusters: number
    nodes: number
    healthyNodes: number
    quarantinedNodes: number
    capacity: number
    allocated: number
    free: number
    pendingGpuJobs: number
    criticalFindings: number
    warningFindings: number
    nodesAffected: number
    workloadsAffected: number
  }
  clusters: FleetCluster[]
}

const utilizationTone = (ratio: number) =>
  ratio >= 0.9
    ? 'bg-destructive'
    : ratio >= 0.7
      ? 'bg-amber-500'
      : 'bg-emerald-500'

const statusTone: Record<string, string> = {
  healthy: 'border-emerald-500/40 text-emerald-600 dark:text-emerald-400',
  degraded: 'border-amber-500/50 text-amber-600 dark:text-amber-400',
  unreachable: 'border-destructive/50 text-destructive',
}

function FleetClusterCard({
  cluster,
  onOpen,
}: {
  cluster: FleetCluster
  onOpen: (name: string) => void
}) {
  const { t } = useTranslation()
  const unreachable = cluster.status === 'unreachable'
  const noGpu = !unreachable && cluster.nodes === 0 && cluster.capacity === 0
  const ratio = cluster.capacity > 0 ? cluster.allocated / cluster.capacity : 0
  const statusKey = noGpu ? 'noGpu' : cluster.status
  const affected = cluster.nodesAffected > 0 || cluster.workloadsAffected > 0

  return (
    <Card
      className={
        cluster.status === 'unreachable'
          ? 'border-destructive/40'
          : cluster.status === 'degraded'
            ? 'border-amber-500/30'
            : undefined
      }
    >
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-mono break-all">{cluster.cluster}</span>
              {cluster.version ? (
                <span className="text-[11px] font-normal text-muted-foreground">
                  {cluster.version}
                </span>
              ) : null}
            </CardTitle>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-1.5">
            <Badge
              variant="outline"
              className={`text-[10px] ${statusTone[cluster.status] ?? ''}`}
            >
              {t(`gpuFleet.status.${statusKey}`, {
                defaultValue: cluster.status,
              })}
            </Badge>
            {cluster.criticalFindings > 0 ? (
              <Badge variant="destructive" className="text-[10px]">
                {t('gpuFleet.card.criticals', {
                  count: cluster.criticalFindings,
                })}
              </Badge>
            ) : null}
            {cluster.warningFindings > 0 ? (
              <Badge
                variant="outline"
                className="border-amber-500/50 text-[10px] text-amber-600"
              >
                {t('gpuFleet.card.warnings', {
                  count: cluster.warningFindings,
                })}
              </Badge>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {unreachable ? (
          <div className="space-y-2 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs">
            <p className="flex items-start gap-2 text-destructive">
              <IconAlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span className="font-mono break-all">
                {cluster.error || t('gpuFleet.card.unreachableHint')}
              </span>
            </p>
          </div>
        ) : (
          <>
            {cluster.capacity > 0 ? (
              <div>
                <div className="mb-1.5 flex items-center justify-between text-[11px] text-muted-foreground">
                  <span>
                    {t('gpuFleet.card.gpusValue', {
                      allocated: cluster.allocated,
                      capacity: cluster.capacity,
                    })}
                  </span>
                  <span className="tabular-nums">
                    {t('gpuFleet.card.utilization', {
                      percent: Math.round(ratio * 100),
                    })}
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    className={`h-full rounded-full ${utilizationTone(ratio)}`}
                    style={{ width: `${Math.round(ratio * 100)}%` }}
                  />
                </div>
              </div>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t('gpuFleet.card.noGpu')}
              </p>
            )}

            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                <p className="text-[10px] text-muted-foreground">
                  {t('gpuFleet.card.nodes')}
                </p>
                <p className="mt-0.5 text-sm font-semibold tabular-nums">
                  {t('gpuFleet.card.nodesValue', {
                    healthy: cluster.healthyNodes,
                    total: cluster.nodes,
                  })}
                </p>
              </div>
              <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                <p className="text-[10px] text-muted-foreground">
                  {t('gpuFleet.card.gpus')}
                </p>
                <p className="mt-0.5 text-sm font-semibold tabular-nums">
                  {t('gpuFleet.card.gpusValue', {
                    allocated: cluster.allocated,
                    capacity: cluster.capacity,
                  })}
                </p>
              </div>
              <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                <p className="text-[10px] text-muted-foreground">
                  {t('gpuFleet.card.pending')}
                </p>
                <p
                  className={`mt-0.5 text-sm font-semibold tabular-nums ${
                    cluster.pendingGpuJobs > 0 ? 'text-amber-600' : ''
                  }`}
                >
                  {t('gpuFleet.card.pendingValue', {
                    count: cluster.pendingGpuJobs,
                  })}
                </p>
              </div>
              <div className="rounded-md border bg-muted/20 px-2.5 py-2">
                <p className="text-[10px] text-muted-foreground">
                  {t('gpuFleet.card.free')}
                </p>
                <p className="mt-0.5 text-sm font-semibold tabular-nums">
                  {cluster.free}
                </p>
              </div>
            </div>

            {affected ? (
              <p className="text-[11px] text-muted-foreground">
                {t('gpuFleet.card.affected', {
                  nodes: cluster.nodesAffected,
                  workloads: cluster.workloadsAffected,
                })}
              </p>
            ) : null}
          </>
        )}

        {(cluster.notes ?? []).length > 0 ? (
          <div className="rounded-md border border-amber-500/30 bg-amber-500/5 px-2.5 py-1.5 text-[11px]">
            <p className="flex items-center gap-1.5 font-medium text-amber-600">
              <IconAlertTriangle className="h-3.5 w-3.5" />
              {t('gpuFleet.card.notes')}
            </p>
            <ul className="mt-1 list-disc space-y-0.5 pl-4 font-mono text-muted-foreground">
              {cluster.notes?.slice(0, 3).map((note) => (
                <li key={note} className="break-words">
                  {note}
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        <div className="flex justify-end">
          <Button
            variant="outline"
            size="sm"
            onClick={() => onOpen(cluster.cluster)}
          >
            {t('gpuFleet.card.open')}
            <IconArrowRight className="h-3.5 w-3.5" />
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

export function GPUFleetPage() {
  const { t, i18n } = useTranslation()
  usePageTitle(t('nav.gpuFleet'))
  const navigate = useNavigate()

  const query = useQuery({
    queryKey: ['gpu', 'fleet'],
    queryFn: ({ signal }) =>
      apiClient.get<FleetReport>('/gpu/fleet', { signal }),
    refetchInterval: 60_000,
  })

  const report = query.data
  const summary = report?.summary
  const clusters = report?.clusters ?? []
  const usage =
    summary && summary.capacity > 0 ? summary.allocated / summary.capacity : 0
  const generatedAt = report?.generatedAt
    ? new Date(report.generatedAt).toLocaleTimeString(i18n.language, {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
      })
    : ''
  const errorMessage = query.error
    ? query.error instanceof Error
      ? query.error.message
      : String(query.error)
    : ''

  const openCluster = (name: string) => {
    setCurrentCluster(name)
    navigate('/gpu')
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <IconCpu className="h-5 w-5 text-muted-foreground" />
            <h1 className="text-xl font-semibold">{t('gpuFleet.title')}</h1>
          </div>
          <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
            {t('gpuFleet.description')}
          </p>
        </div>
        <div className="flex items-center gap-2">
          {generatedAt ? (
            <span className="text-[11px] text-muted-foreground">
              {t('gpuFleet.generatedAt', { time: generatedAt })}
            </span>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            onClick={() => query.refetch()}
            disabled={query.isFetching}
          >
            <IconRefresh
              className={`h-4 w-4 ${query.isFetching ? 'animate-spin' : ''}`}
            />
            {t('common.actions.refresh')}
          </Button>
        </div>
      </div>

      {query.isLoading && !report ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((row) => (
            <div
              key={row}
              className="h-24 animate-pulse rounded-md border bg-muted/30"
            />
          ))}
        </div>
      ) : errorMessage && !report ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2.5 text-xs">
          <span className="flex items-center gap-2">
            <IconAlertTriangle className="h-4 w-4 text-destructive" />
            {t('gpuFleet.error', { message: errorMessage })}
          </span>
          <Button variant="outline" size="sm" onClick={() => query.refetch()}>
            {t('gpuFleet.retry')}
          </Button>
        </div>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-xs text-muted-foreground">
                  {t('gpuFleet.summary.clusters')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {summary?.clusters ?? 0}
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {t('gpuFleet.summary.clustersHint', {
                    healthy: summary?.healthyClusters ?? 0,
                    degraded: summary?.degradedClusters ?? 0,
                    unreachable: summary?.unreachableClusters ?? 0,
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-xs text-muted-foreground">
                  {t('gpuFleet.summary.capacity')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {summary?.capacity ?? 0}
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {t('gpuFleet.summary.capacityHint', {
                    allocated: summary?.allocated ?? 0,
                    free: summary?.free ?? 0,
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-xs text-muted-foreground">
                  {t('gpuFleet.summary.nodes')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {summary?.nodes ?? 0}
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {t('gpuFleet.summary.nodesHint', {
                    healthy: summary?.healthyNodes ?? 0,
                    quarantined: summary?.quarantinedNodes ?? 0,
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-xs text-muted-foreground">
                  {t('gpuFleet.summary.attention')}
                </p>
                <p className="mt-1 flex items-baseline gap-2">
                  <span
                    className={`text-2xl font-semibold tabular-nums ${
                      (summary?.criticalFindings ?? 0) > 0
                        ? 'text-destructive'
                        : ''
                    }`}
                  >
                    {summary?.criticalFindings ?? 0}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    {t('gpuFleet.summary.criticalLabel')}
                  </span>
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  {t('gpuFleet.summary.attentionHint', {
                    warning: summary?.warningFindings ?? 0,
                    pending: summary?.pendingGpuJobs ?? 0,
                  })}
                </p>
              </CardContent>
            </Card>
          </div>

          {summary && summary.capacity > 0 ? (
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={`h-full rounded-full ${utilizationTone(usage)}`}
                style={{ width: `${Math.round(usage * 100)}%` }}
              />
            </div>
          ) : null}

          {clusters.length === 0 ? (
            <Card>
              <CardContent className="flex flex-col items-center gap-2 px-4 py-10 text-center">
                <IconServer2 className="h-8 w-8 text-muted-foreground" />
                <p className="text-sm font-medium">
                  {t('gpuFleet.empty.title')}
                </p>
                <p className="max-w-md text-xs text-muted-foreground">
                  {t('gpuFleet.empty.description')}
                </p>
              </CardContent>
            </Card>
          ) : (
            <div className="grid gap-3 lg:grid-cols-2">
              {clusters.map((cluster) => (
                <FleetClusterCard
                  key={cluster.cluster}
                  cluster={cluster}
                  onOpen={openCluster}
                />
              ))}
            </div>
          )}
        </>
      )}
    </div>
  )
}
