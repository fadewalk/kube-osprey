import {
  IconAlertTriangle,
  IconCpu,
  IconRefresh,
  IconServer2,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { apiClient } from '@/lib/api-client'
import { useCluster } from '@/hooks/use-cluster'
import { usePageTitle } from '@/hooks/use-page-title'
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
import { GpuDiagnosis, type DiagnosisReport } from '@/components/gpu-diagnosis'

interface WorkloadRef {
  kind: string
  name: string
  namespace: string
  group?: string
  chain?: string[]
}

interface CardOwner {
  namespace: string
  pod: string
  container?: string
  phase?: string
  vgpu?: boolean
  workload?: WorkloadRef
}

interface AcceleratorCard {
  index: number
  uuid?: string
  model?: string
  vendor: string
  owner?: CardOwner
  attribution?: 'uuid' | 'inferred'
}

interface HealthCondition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
  problem?: boolean
}

interface NodeTaint {
  key: string
  value?: string
  effect: string
}

interface NodeGPU {
  name: string
  ready: boolean
  schedulable: boolean
  vendor: string
  model?: string
  driverVersion?: string
  cudaVersion?: string
  migEnabled: boolean
  capacity: number
  allocatable: number
  allocated: number
  free: number
  cards: AcceleratorCard[]
  health?: HealthCondition[]
  taints?: NodeTaint[]
  quarantined: boolean
}

interface Overview {
  nodes: number
  healthyNodes: number
  quarantinedNodes: number
  capacity: number
  allocated: number
  free: number
  pendingGpuJobs: number
}

interface QueuedPod {
  namespace: string
  pod: string
  gpu: number
  reason: string
  message?: string
  age?: string
  hint?: string
  ownerKind?: string
  ownerName?: string
  workload?: WorkloadRef
}

// workloadLabel prefers the orchestration object over the pod, because that is
// the name people use when they talk about a run: "PyTorchJob/train-resnet"
// beats one of its forty replicas.
const workloadLabel = (owner?: CardOwner | QueuedPod) => {
  const workload = owner && 'workload' in owner ? owner.workload : undefined
  if (workload) return `${workload.kind}/${workload.name}`
  if ('pod' in (owner ?? {})) {
    const pod = owner as CardOwner
    return `${pod.namespace}/${pod.pod}`
  }
  return ''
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

function CardTile({ card }: { card: AcceleratorCard }) {
  const { t } = useTranslation()
  const ownerLabel = card.owner
    ? card.owner.workload
      ? `${card.owner.workload.kind}/${card.owner.workload.name} · ${card.owner.namespace}/${card.owner.pod}`
      : `${card.owner.namespace}/${card.owner.pod}`
    : ''
  const label = card.owner
    ? `#${card.index} · ${ownerLabel}`
    : `#${card.index} · ${t('gpu.card.idle')}`
  return (
    <div
      title={label}
      aria-label={label}
      className={`h-6 rounded-sm border transition-colors ${
        card.owner
          ? card.attribution === 'uuid'
            ? 'border-primary bg-primary/85'
            : 'border-primary/60 bg-primary/25'
          : 'border-dashed border-muted-foreground/40 bg-transparent'
      }`}
    />
  )
}

function NodeCard({ node }: { node: NodeGPU }) {
  const { t } = useTranslation()
  const ratio = node.capacity > 0 ? node.allocated / node.capacity : 0
  const cards = node.cards ?? []
  const owners = cards.filter((card) => card.owner)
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

        {owners.length > 0 ? (
          <ul className="space-y-1.5">
            {owners.map((card) => (
              <li
                key={card.index}
                className="flex items-center justify-between gap-2 text-xs"
              >
                <span className="min-w-0 truncate">
                  <span className="font-mono">
                    <span className="text-muted-foreground">#{card.index}</span>{' '}
                    {workloadLabel(card.owner)}
                  </span>
                  <span
                    className="block truncate text-[10px] text-muted-foreground"
                    title={(card.owner?.workload?.chain ?? []).join(' <- ')}
                  >
                    {card.owner?.namespace}/{card.owner?.pod}
                  </span>
                </span>
                <Badge
                  variant={
                    card.attribution === 'uuid' ? 'secondary' : 'outline'
                  }
                  className="shrink-0 text-[10px]"
                  title={
                    card.attribution === 'uuid'
                      ? t('gpu.attribution.uuidHint')
                      : t('gpu.attribution.inferredHint')
                  }
                >
                  {card.attribution === 'uuid'
                    ? t('gpu.attribution.uuid')
                    : t('gpu.attribution.inferred')}
                </Badge>
              </li>
            ))}
          </ul>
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
      apiClient.get<{ nodes: NodeGPU[] }>('/gpu/nodes', { signal }),
    enabled,
    refetchInterval: 30000,
  })
  const queueQuery = useQuery({
    queryKey: ['gpu', 'queue', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<{ pods: QueuedPod[] }>('/gpu/queue', { signal }),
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

  const overview = overviewQuery.data
  const nodes = nodesQuery.data?.nodes ?? []
  const queued = queueQuery.data?.pods ?? []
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
  }

  const diagnosisError = diagnosisQuery.error
    ? diagnosisQuery.error instanceof Error
      ? diagnosisQuery.error.message
      : String(diagnosisQuery.error)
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

      <GpuDiagnosis
        key={currentCluster ?? 'none'}
        report={diagnosisQuery.data}
        loading={diagnosisQuery.isLoading || diagnosisQuery.isFetching}
        error={diagnosisError}
        onRetry={() => {
          diagnosisQuery.refetch()
        }}
      />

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

      <Card>
        <CardHeader className="pb-2">
          <div className="flex items-center gap-2">
            <IconAlertTriangle className="h-4 w-4 text-muted-foreground" />
            <CardTitle className="text-sm">{t('gpu.queue.title')}</CardTitle>
          </div>
          <p className="text-xs text-muted-foreground">
            {t('gpu.queue.description')}
          </p>
        </CardHeader>
        <CardContent>
          {queued.length === 0 ? (
            <p className="py-3 text-sm text-muted-foreground">
              {t('gpu.queue.empty')}
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('gpu.queue.workload')}</TableHead>
                  <TableHead className="w-16 text-right">
                    {t('gpu.queue.gpu')}
                  </TableHead>
                  <TableHead className="w-40">
                    {t('gpu.queue.reason')}
                  </TableHead>
                  <TableHead>{t('gpu.queue.message')}</TableHead>
                  <TableHead className="w-20 text-right">
                    {t('gpu.queue.age')}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {queued.map((pod) => (
                  <TableRow key={`${pod.namespace}/${pod.pod}`}>
                    <TableCell className="text-xs">
                      <div className="font-mono">
                        {pod.workload
                          ? `${pod.workload.kind}/${pod.workload.name}`
                          : pod.pod}
                      </div>
                      <div
                        className="text-[10px] text-muted-foreground"
                        title={(pod.workload?.chain ?? []).join(' <- ')}
                      >
                        {pod.namespace}
                        {pod.workload ? ` · ${pod.pod}` : ''}
                      </div>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {pod.gpu}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          pod.reason === 'InsufficientGPU'
                            ? 'secondary'
                            : 'outline'
                        }
                        className="text-[10px]"
                        title={pod.hint}
                      >
                        {t(`gpu.reasons.${pod.reason}`, pod.reason)}
                      </Badge>
                    </TableCell>
                    <TableCell className="max-w-[28rem] text-xs text-muted-foreground">
                      <span className="line-clamp-2">{pod.message}</span>
                    </TableCell>
                    <TableCell className="text-right text-xs text-muted-foreground">
                      {pod.age}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <SchedulingCard />
    </div>
  )
}
