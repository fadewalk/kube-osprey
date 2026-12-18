import { useState } from 'react'
import { IconCpu, IconRefresh, IconServer2 } from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { apiClient } from '@/lib/api-client'
import {
  cardOwners,
  DEFAULT_FINOPS_CURRENCY,
  DEFAULT_FINOPS_UTIL_THRESHOLD,
  DEFAULT_FINOPS_WINDOW,
  fetchGPUFinOps,
  fetchGPUNodes,
  gpuWorkloadLabel,
  type FinOpsCurrency,
  type FinOpsWindow,
  type Card as GpuCard,
  type NodeGPU,
} from '@/lib/api/gpu'
import { useCluster } from '@/hooks/use-cluster'
import { usePageTitle } from '@/hooks/use-page-title'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { GpuDiagnosis, type DiagnosisReport } from '@/components/gpu-diagnosis'
import { GpuFinops } from '@/components/gpu-finops'
import { GpuHistoryChart } from '@/components/gpu-history-chart'
import { GpuQueue, type QueueReport } from '@/components/gpu-queue'
import {
  GpuCardRow,
  GpuMigProfiles,
  GpuNodeTelemetrySummary,
} from '@/components/resource-gpu-section'

interface Overview {
  nodes: number
  healthyNodes: number
  quarantinedNodes: number
  capacity: number
  allocated: number
  free: number
  pendingGpuJobs: number
}

interface SchedulingReport {
  kueue?: {
    version: string
    clusterQueues: {
      name: string
      pending: number
      admitting: number
      stopped?: boolean
      condition?: string
      flavors?: {
        name: string
        resources: { name: string; total: string; borrowed?: string }[]
      }[]
    }[]
    pending: {
      namespace: string
      name: string
      localQueue?: string
      clusterQueue?: string
      priority?: number
      reason?: string
      message?: string
      age?: string
    }[]
    localQueues?: {
      namespace: string
      name: string
      clusterQueue?: string
      pending: number
      admitting: number
    }[]
  }
  volcano?: {
    version: string
    podGroups: {
      namespace: string
      name: string
      phase?: string
      minMember: number
      running: number
      queue?: string
      age?: string
      ready: boolean
    }[]
  }
  notes?: string[]
}

// SchedulingCard answers the question the rest of the page cannot: a pending
// job may be waiting for cards, or it may be waiting for quota admission or for
// a gang to fill up. Kueue and Volcano are both read; either may be absent.
function SchedulingCard() {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['gpu', 'scheduling'],
    queryFn: ({ signal }) =>
      apiClient.get<SchedulingReport>('/gpu/scheduling', { signal }),
    refetchInterval: 30_000,
  })

  const queues = data?.kueue?.clusterQueues ?? []
  const kueuePending = data?.kueue?.pending ?? []
  const podGroups = data?.volcano?.podGroups ?? []
  const stuckGangs = podGroups.filter((group) => !group.ready)
  if (
    queues.length === 0 &&
    stuckGangs.length === 0 &&
    kueuePending.length === 0
  ) {
    return null
  }

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-sm">{t('gpu.scheduling.title')}</CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('gpu.scheduling.description')}
        </p>
      </CardHeader>
      <CardContent className="grid gap-4">
        {queues.length > 0 ? (
          <div className="grid gap-2">
            <p className="text-xs font-medium">{t('gpu.scheduling.kueue')}</p>
            <div className="flex flex-wrap gap-2">
              {queues.map((queue) => {
                const gpu = queue.flavors
                  ?.flatMap((flavor) => flavor.resources)
                  .find((resource) => resource.name.includes('gpu'))
                return (
                  <div
                    key={queue.name}
                    className="rounded-md border px-3 py-2 text-xs"
                  >
                    <div className="flex items-center gap-2 font-mono">
                      {queue.name}
                      {queue.stopped ? (
                        <Badge variant="destructive" className="text-[10px]">
                          {t('gpu.scheduling.held')}
                        </Badge>
                      ) : null}
                    </div>
                    <div className="mt-1 text-muted-foreground">
                      {t('gpu.scheduling.queueLine', {
                        used: gpu?.total ?? '0',
                        pending: queue.pending,
                        admitting: queue.admitting,
                      })}
                      {gpu?.borrowed && gpu.borrowed !== '0'
                        ? ` · ${t('gpu.scheduling.borrowed', { count: gpu.borrowed })}`
                        : ''}
                    </div>
                  </div>
                )
              })}
            </div>
          </div>
        ) : null}

        {kueuePending.length > 0 ? (
          <div className="grid gap-1">
            <p className="text-xs font-medium">{t('gpu.scheduling.waiting')}</p>
            <ul className="space-y-1 text-xs">
              {kueuePending.slice(0, 6).map((item) => (
                <li key={`${item.namespace}/${item.name}`} className="truncate">
                  <span className="font-mono">
                    {item.namespace}/{item.name}
                  </span>
                  <span className="ml-2 text-muted-foreground">
                    {item.localQueue ?? ''}
                    {item.reason ? ` · ${item.reason}` : ''}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ) : null}

        {stuckGangs.length > 0 ? (
          <div className="grid gap-1">
            <p className="text-xs font-medium">{t('gpu.scheduling.gangs')}</p>
            <ul className="space-y-1 text-xs">
              {stuckGangs.slice(0, 6).map((group) => (
                <li
                  key={`${group.namespace}/${group.name}`}
                  className="truncate"
                >
                  <span className="font-mono">
                    {group.namespace}/{group.name}
                  </span>
                  <span className="ml-2 text-amber-600 tabular-nums">
                    {group.running}/{group.minMember}
                  </span>
                  <span className="ml-2 text-muted-foreground">
                    {group.phase ?? ''}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

const utilizationTone = (ratio: number) =>
  ratio >= 0.9
    ? 'bg-destructive'
    : ratio >= 0.7
      ? 'bg-amber-500'
      : 'bg-emerald-500'

function CardTile({ card }: { card: GpuCard }) {
  const { t } = useTranslation()
  const owners = cardOwners(card)
  const label = [
    `#${card.index}`,
    card.migProfile
      ? t('gpu.resource.mig', { profile: card.migProfile })
      : null,
    owners.length === 0
      ? t('gpu.card.idle')
      : owners.length === 1
        ? gpuWorkloadLabel(owners[0])
        : t('gpu.card.shared', { count: owners.length }),
    card.telemetry?.live
      ? t('gpu.card.telemetryTitle', {
          util: Math.round(card.telemetry.utilPct),
          temp: Math.round(card.telemetry.tempCelsius),
          power: Math.round(card.telemetry.powerWatts),
        })
      : null,
  ]
    .filter(Boolean)
    .join(' · ')
  // Occupancy overlays stay legible on the solid exact-attribution fill; the
  // lighter inferred fill keeps the muted tone.
  const overlayTone =
    owners.length > 0 && card.attribution === 'uuid'
      ? 'text-primary-foreground'
      : 'text-muted-foreground'
  return (
    <div
      title={label}
      aria-label={label}
      className={`relative flex h-6 items-center justify-center overflow-hidden rounded-sm border transition-colors ${
        owners.length > 0
          ? card.attribution === 'uuid'
            ? 'border-primary bg-primary/85'
            : 'border-primary/60 bg-primary/25'
          : 'border-dashed border-muted-foreground/40 bg-transparent'
      } ${
        card.telemetry && card.telemetry.xidErrors > 0
          ? 'ring-1 ring-destructive'
          : ''
      }`}
    >
      {owners.length > 1 ? (
        <span
          className={`font-mono text-[9px] font-semibold leading-none ${overlayTone}`}
        >
          ×{owners.length}
        </span>
      ) : card.migProfile ? (
        <span className={`font-mono text-[9px] leading-none ${overlayTone}`}>
          MIG
        </span>
      ) : null}
    </div>
  )
}

function NodeCard({ node }: { node: NodeGPU }) {
  const { t } = useTranslation()
  const ratio = node.capacity > 0 ? node.allocated / node.capacity : 0
  const cards = node.cards ?? []
  // Cards worth a detail row: occupied, carrying live telemetry or a MIG slice.
  const detailCards = cards.filter(
    (card) => cardOwners(card).length > 0 || card.telemetry || card.migProfile
  )
  const taintGroups = Object.entries(
    (node.taints ?? [])
      .filter(
        (taint) => taint.effect === 'NoSchedule' || taint.effect === 'NoExecute'
      )
      .reduce<
        Record<string, { key: string; value?: string; effects: string[] }>
      >((acc, taint) => {
        const entry = acc[taint.key] ?? {
          key: taint.key,
          value: taint.value,
          effects: [],
        }
        if (!entry.effects.includes(taint.effect))
          entry.effects.push(taint.effect)
        acc[taint.key] = entry
        return acc
      }, {})
  ).map(([, entry]) => entry)
  const unhealthy = !node.ready || node.quarantined

  return (
    <Card className={unhealthy ? 'border-amber-500/40' : undefined}>
      <CardHeader className="pb-3">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle className="truncate font-mono text-sm">
              {node.name}
            </CardTitle>
            <p className="mt-1 truncate text-xs text-muted-foreground">
              {[
                node.model,
                node.vendor.toUpperCase(),
                node.migEnabled ? 'MIG' : null,
              ]
                .filter(Boolean)
                .join(' · ') || t('gpu.node.modelUnknown')}
            </p>
          </div>
          <div className="flex shrink-0 flex-wrap justify-end gap-1">
            {node.quarantined ? (
              <Badge
                variant="secondary"
                className="border-amber-500/50 text-amber-600"
              >
                {t('gpu.node.quarantined')}
              </Badge>
            ) : null}
            {!node.ready ? (
              <Badge variant="destructive">{t('gpu.node.notReady')}</Badge>
            ) : null}
            {node.ready && !node.quarantined && node.schedulable ? (
              <Badge variant="secondary" className="text-emerald-600">
                {t('gpu.node.ready')}
              </Badge>
            ) : null}
            {!node.schedulable && !node.quarantined ? (
              <Badge variant="secondary">{t('gpu.node.cordoned')}</Badge>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {node.telemetrySummary || (node.migProfiles ?? []).length > 0 ? (
          <div className="space-y-1.5">
            {node.telemetrySummary ? (
              <GpuNodeTelemetrySummary summary={node.telemetrySummary} />
            ) : null}
            <GpuMigProfiles profiles={node.migProfiles ?? []} />
          </div>
        ) : null}

        <div>
          <div className="mb-2 flex items-baseline justify-between text-xs text-muted-foreground">
            <span>
              {t('gpu.node.usage', {
                allocated: node.allocated,
                capacity: node.capacity,
              })}
            </span>
            <span className="font-mono">
              {t('gpu.node.free', { count: node.free })}
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
            <div
              className={`h-full rounded-full ${utilizationTone(ratio)}`}
              style={{ width: `${Math.round(ratio * 100)}%` }}
            />
          </div>
        </div>

        <div
          className="grid gap-1"
          style={{
            gridTemplateColumns: `repeat(${Math.min(Math.max(node.capacity, 1), 8)}, minmax(0, 1fr))`,
          }}
        >
          {cards.map((card) => (
            <CardTile key={card.index} card={card} />
          ))}
        </div>

        {detailCards.length > 0 ? (
          <div className="space-y-2">
            {detailCards.map((card) => (
              <GpuCardRow key={card.index} nodeName={node.name} card={card} />
            ))}
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">
            {t('gpu.node.allIdle')}
          </p>
        )}

        {(node.health ?? []).length > 0 ? (
          <div className="flex flex-wrap gap-1">
            {node.health?.map((condition) => (
              <Badge
                key={condition.type}
                variant={condition.problem ? 'destructive' : 'secondary'}
                title={[condition.type, condition.message]
                  .filter(Boolean)
                  .join(' · ')}
                className="text-[10px]"
              >
                {condition.reason || condition.type}
              </Badge>
            ))}
          </div>
        ) : null}

        {taintGroups.length > 0 ? (
          <div className="flex flex-wrap gap-1">
            {taintGroups.map((taint) => (
              <Badge
                key={taint.key}
                variant="outline"
                className="text-[10px] text-amber-600"
                title={taint.effects.join(', ')}
              >
                {taint.key}
                {taint.value ? `=${taint.value}` : ''}
                <span className="ml-1 opacity-60">
                  {taint.effects.length === 2
                    ? 'NoSchedule+NoExecute'
                    : taint.effects[0]}
                </span>
              </Badge>
            ))}
          </div>
        ) : null}

        {node.driverVersion || node.cudaVersion ? (
          <p className="font-mono text-[11px] text-muted-foreground">
            {node.driverVersion ? `driver ${node.driverVersion}` : ''}
            {node.driverVersion && node.cudaVersion ? ' · ' : ''}
            {node.cudaVersion ? `CUDA ${node.cudaVersion}` : ''}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

export function GPUPage() {
  const { t } = useTranslation()
  usePageTitle(t('nav.gpu'))
  const { currentCluster } = useCluster()
  const enabled = !!currentCluster
  const [finopsWindow, setFinopsWindow] = useState<FinOpsWindow>(
    DEFAULT_FINOPS_WINDOW
  )
  const [finopsThreshold, setFinopsThreshold] = useState<number>(
    DEFAULT_FINOPS_UTIL_THRESHOLD
  )
  const [finopsCurrency, setFinopsCurrency] = useState<FinOpsCurrency>(
    DEFAULT_FINOPS_CURRENCY
  )
  // 0 means "no override": costs mix per-model reference rates server-side.
  const [finopsHourlyRate, setFinopsHourlyRate] = useState<number>(0)
  const [trendsNode, setTrendsNode] = useState<string>('all')

  const overviewQuery = useQuery({
    queryKey: ['gpu', 'overview', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<Overview>('/gpu/overview', { signal }),
    enabled,
    refetchInterval: 30000,
  })
  const nodesQuery = useQuery({
    queryKey: ['gpu', 'nodes', currentCluster],
    queryFn: ({ signal }) =>
      fetchGPUNodes(currentCluster ?? '', undefined, signal),
    enabled,
    refetchInterval: 30000,
  })
  const queueQuery = useQuery({
    queryKey: ['gpu', 'queue', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<QueueReport>('/gpu/queue', { signal }),
    enabled,
    refetchInterval: 30000,
  })
  const diagnosisQuery = useQuery({
    queryKey: ['gpu', 'diagnosis', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<DiagnosisReport>('/gpu/diagnosis', { signal }),
    enabled,
    refetchInterval: 30000,
    retry: false,
  })
  const finopsQuery = useQuery({
    queryKey: [
      'gpu',
      'finops',
      currentCluster,
      finopsWindow,
      finopsThreshold,
      finopsCurrency,
      finopsHourlyRate,
    ],
    queryFn: ({ signal }) =>
      fetchGPUFinOps(
        currentCluster ?? '',
        finopsWindow,
        finopsThreshold,
        finopsCurrency,
        finopsHourlyRate,
        signal
      ),
    enabled,
    refetchInterval: 60000,
    retry: false,
  })

  const overview = overviewQuery.data
  const nodes = nodesQuery.data ?? []
  const loading = overviewQuery.isLoading || nodesQuery.isLoading
  const usage =
    overview && overview.capacity > 0
      ? overview.allocated / overview.capacity
      : 0

  const refresh = () => {
    overviewQuery.refetch()
    nodesQuery.refetch()
    queueQuery.refetch()
    diagnosisQuery.refetch()
    finopsQuery.refetch()
  }

  const diagnosisError = diagnosisQuery.error
    ? diagnosisQuery.error instanceof Error
      ? diagnosisQuery.error.message
      : String(diagnosisQuery.error)
    : undefined
  const finopsError = finopsQuery.error
    ? finopsQuery.error instanceof Error
      ? finopsQuery.error.message
      : String(finopsQuery.error)
    : undefined

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <IconCpu className="h-5 w-5 text-muted-foreground" />
            <h1 className="text-xl font-semibold">{t('gpu.title')}</h1>
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            {t('gpu.description')}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={refresh}>
          <IconRefresh className="h-4 w-4" />
          {t('common.actions.refresh')}
        </Button>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.capacity')}
            </p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.capacity ?? 0)}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('gpu.summary.nodes', {
                count: overview?.nodes ?? 0,
                healthy: overview?.healthyNodes ?? 0,
              })}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.allocated')}
            </p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.allocated ?? 0)}
            </p>
            <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={`h-full rounded-full ${utilizationTone(usage)}`}
                style={{ width: `${Math.round(usage * 100)}%` }}
              />
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.free')}
            </p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.free ?? 0)}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('gpu.summary.quarantined', {
                count: overview?.quarantinedNodes ?? 0,
              })}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.pending')}
            </p>
            <p
              className={`mt-1 text-2xl font-semibold tabular-nums ${
                (overview?.pendingGpuJobs ?? 0) > 0 ? 'text-amber-500' : ''
              }`}
            >
              {loading ? '—' : (overview?.pendingGpuJobs ?? 0)}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('gpu.summary.pendingHint')}
            </p>
          </CardContent>
        </Card>
      </div>

      <Tabs defaultValue="nodes">
        <TabsList className="flex-wrap">
          <TabsTrigger value="nodes">{t('gpu.tabs.nodes')}</TabsTrigger>
          <TabsTrigger value="queue">{t('gpu.tabs.queue')}</TabsTrigger>
          <TabsTrigger value="diagnosis">{t('gpu.tabs.diagnosis')}</TabsTrigger>
          <TabsTrigger value="scheduler">{t('gpu.tabs.scheduler')}</TabsTrigger>
          <TabsTrigger value="finops">{t('gpu.tabs.finops')}</TabsTrigger>
          <TabsTrigger value="trends">{t('gpu.tabs.trends')}</TabsTrigger>
        </TabsList>

        <TabsContent value="nodes" className="mt-2">
          {!loading && nodes.length === 0 ? (
            <Card>
              <CardContent className="flex flex-col items-center gap-2 px-4 py-10 text-center">
                <IconServer2 className="h-8 w-8 text-muted-foreground" />
                <p className="text-sm font-medium">{t('gpu.empty.title')}</p>
                <p className="max-w-md text-xs text-muted-foreground">
                  {t('gpu.empty.description')}
                </p>
              </CardContent>
            </Card>
          ) : (
            <div className="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
              {nodes.map((node) => (
                <NodeCard key={node.name} node={node} />
              ))}
            </div>
          )}
        </TabsContent>

        <TabsContent value="queue" className="mt-2">
          <GpuQueue
            key={currentCluster ?? 'none'}
            report={queueQuery.data}
            loading={queueQuery.isLoading || queueQuery.isFetching}
          />
        </TabsContent>

        <TabsContent value="diagnosis" className="mt-2">
          <GpuDiagnosis
            key={currentCluster ?? 'none'}
            cluster={currentCluster ?? undefined}
            report={diagnosisQuery.data}
            loading={diagnosisQuery.isLoading || diagnosisQuery.isFetching}
            error={diagnosisError}
            onRetry={() => {
              diagnosisQuery.refetch()
            }}
          />
        </TabsContent>

        <TabsContent value="scheduler" className="mt-2">
          <SchedulingCard />
        </TabsContent>

        <TabsContent value="finops" className="mt-2">
          <GpuFinops
            key={currentCluster ?? 'none'}
            report={finopsQuery.data}
            loading={finopsQuery.isLoading || finopsQuery.isFetching}
            error={finopsError}
            onRetry={() => {
              finopsQuery.refetch()
            }}
            cluster={currentCluster ?? ''}
            window={finopsWindow}
            onWindowChange={setFinopsWindow}
            utilThreshold={finopsThreshold}
            onUtilThresholdChange={setFinopsThreshold}
            currency={finopsCurrency}
            onCurrencyChange={setFinopsCurrency}
            hourlyRate={finopsHourlyRate}
            onHourlyRateChange={setFinopsHourlyRate}
          />
        </TabsContent>

        <TabsContent value="trends" className="mt-2 space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs text-muted-foreground">
              {t('gpu.trends.scopeLabel')}
            </span>
            <Select value={trendsNode} onValueChange={setTrendsNode}>
              <SelectTrigger
                className="h-8 w-64 text-xs"
                aria-label={t('gpu.trends.scopeLabel')}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all" className="text-xs">
                  {t('gpu.trends.allNodes')}
                </SelectItem>
                {nodes.map((node) => (
                  <SelectItem
                    key={node.name}
                    value={node.name}
                    className="font-mono text-xs"
                  >
                    {node.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <GpuHistoryChart
            cluster={currentCluster ?? ''}
            node={trendsNode === 'all' ? undefined : trendsNode}
          />
        </TabsContent>
      </Tabs>
    </div>
  )
}
