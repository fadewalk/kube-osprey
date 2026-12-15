import { useCallback, useEffect, useRef, useState } from 'react'
import { apiClient } from '@kite-dev/plugin-sdk/api'
import { useCluster, usePageTitle } from '@kite-dev/plugin-sdk/hooks'
import { Badge, Button, Card, CardContent } from '@kite-dev/plugin-sdk/ui'

import { useTranslation } from '../i18n'
import styles from './gpu.module.css'

interface WorkloadRef {
  kind: string
  name: string
  namespace: string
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
  cards?: AcceleratorCard[]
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
  workload?: WorkloadRef
}

interface SchedulingReport {
  kueue?: {
    clusterQueues: {
      name: string
      pending: number
      admitting: number
      stopped?: boolean
      flavors?: {
        name: string
        resources: { name: string; total: string; borrowed?: string }[]
      }[]
    }[]
    pending: { namespace: string; name: string; localQueue?: string; reason?: string }[]
  }
  volcano?: {
    podGroups: {
      namespace: string
      name: string
      phase?: string
      minMember: number
      running: number
      ready: boolean
    }[]
  }
}

const POLL_MS = 30000

const REASON_KEYS = {
  InsufficientGPU: 'reasons.InsufficientGPU',
  TaintMismatch: 'reasons.TaintMismatch',
  SelectorMismatch: 'reasons.SelectorMismatch',
  Unschedulable: 'reasons.Unschedulable',
  Unknown: 'reasons.Unknown',
} as const

type ReasonKey = keyof typeof REASON_KEYS

const reasonLabel = (reason: string) =>
  REASON_KEYS[reason as ReasonKey] ?? 'reasons.Unknown'

function utilizationClass(ratio: number) {
  if (ratio >= 0.9) return styles.barHigh
  if (ratio >= 0.7) return styles.barMid
  return styles.barLow
}

function TaintList({ taints }: { taints?: NodeTaint[] }) {
  const groups = new Map<string, { key: string; value?: string; effects: string[] }>()
  for (const taint of taints ?? []) {
    if (taint.effect !== 'NoSchedule' && taint.effect !== 'NoExecute') continue
    const entry = groups.get(taint.key) ?? { key: taint.key, value: taint.value, effects: [] }
    if (!entry.effects.includes(taint.effect)) entry.effects.push(taint.effect)
    groups.set(taint.key, entry)
  }
  if (groups.size === 0) return null
  return (
    <div className={styles.chips}>
      {Array.from(groups.values()).map((group) => (
        <span key={group.key} className={`${styles.chip} ${styles.chipWarn}`}>
          {group.key}
          {group.value ? `=${group.value}` : ''}
          <span className={styles.chipEffect}>
            {group.effects.length === 2 ? 'NoSchedule+NoExecute' : group.effects[0]}
          </span>
        </span>
      ))}
    </div>
  )
}

function NodeCard({ node }: { node: NodeGPU }) {
  const { t } = useTranslation()
  const cards = node.cards ?? []
  const owners = cards.filter((card) => card.owner)
  const ratio = node.capacity > 0 ? node.allocated / node.capacity : 0
  const unhealthy = !node.ready || node.quarantined

  return (
    <Card className={unhealthy ? styles.cardWarn : undefined}>
      <CardContent className={styles.nodeBody}>
        <div className={styles.nodeHead}>
          <div className={styles.nodeTitle}>
            <span className={styles.nodeName}>{node.name}</span>
            <span className={styles.nodeMeta}>
              {[node.model, node.vendor.toUpperCase(), node.migEnabled ? 'MIG' : null]
                .filter(Boolean)
                .join(' · ') || t('node.modelUnknown')}
            </span>
          </div>
          <div className={styles.chips}>
            {node.quarantined ? (
              <Badge variant="secondary">{t('node.quarantined')}</Badge>
            ) : null}
            {!node.ready ? <Badge variant="destructive">{t('node.notReady')}</Badge> : null}
            {node.ready && node.schedulable && !node.quarantined ? (
              <Badge variant="secondary">{t('node.ready')}</Badge>
            ) : null}
          </div>
        </div>

        <div>
          <div className={styles.usageRow}>
            <span>
              {t('node.usage', { allocated: node.allocated, capacity: node.capacity })}
            </span>
            <span>{t('node.free', { n: node.free })}</span>
          </div>
          <div className={styles.bar}>
            <div
              className={`${styles.barFill} ${utilizationClass(ratio)}`}
              style={{ width: `${Math.round(ratio * 100)}%` }}
            />
          </div>
        </div>

        <div
          className={styles.tiles}
          style={{ gridTemplateColumns: `repeat(${Math.min(Math.max(node.capacity, 1), 8)}, minmax(0, 1fr))` }}
        >
          {cards.map((card) => {
            const label = card.owner
              ? `#${card.index} · ${card.owner.namespace}/${card.owner.pod}`
              : `#${card.index} · ${t('card.idle')}`
            const tone = !card.owner
              ? styles.tileIdle
              : card.attribution === 'uuid'
                ? styles.tileExact
                : styles.tileInferred
            return <span key={card.index} className={`${styles.tile} ${tone}`} title={label} aria-label={label} />
          })}
        </div>

        {owners.length > 0 ? (
          <ul className={styles.owners}>
            {owners.map((card) => (
              <li key={card.index}>
                <span className={styles.ownerName}>
                  <span className={styles.ownerIndex}>#{card.index}</span>{' '}
                  {card.owner?.workload
                    ? `${card.owner.workload.kind}/${card.owner.workload.name}`
                    : `${card.owner?.namespace}/${card.owner?.pod}`}
                </span>
                <Badge variant={card.attribution === 'uuid' ? 'secondary' : 'outline'}>
                  {card.attribution === 'uuid' ? t('attribution.uuid') : t('attribution.inferred')}
                </Badge>
              </li>
            ))}
          </ul>
        ) : (
          <p className={styles.muted}>{t('node.allIdle')}</p>
        )}

        {(node.health ?? []).length > 0 ? (
          <div className={styles.chips}>
            {node.health?.map((condition) => (
              <Badge
                key={condition.type}
                variant={condition.problem ? 'destructive' : 'secondary'}
                title={[condition.type, condition.message].filter(Boolean).join(' · ')}
              >
                {condition.reason || condition.type}
              </Badge>
            ))}
          </div>
        ) : null}

        <TaintList taints={node.taints} />

        {node.driverVersion || node.cudaVersion ? (
          <p className={styles.mono}>
            {node.driverVersion ? `driver ${node.driverVersion}` : ''}
            {node.driverVersion && node.cudaVersion ? ' · ' : ''}
            {node.cudaVersion ? `CUDA ${node.cudaVersion}` : ''}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

export default function GpuPage() {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()
  usePageTitle(t('navigation.gpu'))

  const [overview, setOverview] = useState<Overview>()
  const [nodes, setNodes] = useState<NodeGPU[]>([])
  const [queued, setQueued] = useState<QueuedPod[]>([])
  const [scheduling, setScheduling] = useState<SchedulingReport>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string>()
  const alive = useRef(true)

  const load = useCallback(async () => {
    if (!currentCluster) return
    try {
      const [nextOverview, nextNodes, nextQueue, nextScheduling] = await Promise.all([
        apiClient.get<Overview>('/gpu/overview'),
        apiClient.get<{ nodes: NodeGPU[] }>('/gpu/nodes'),
        apiClient.get<{ pods: QueuedPod[] }>('/gpu/queue'),
        apiClient.get<SchedulingReport>('/gpu/scheduling').catch(() => undefined),
      ])
      if (!alive.current) return
      setOverview(nextOverview)
      setNodes(nextNodes.nodes ?? [])
      setQueued(nextQueue.pods ?? [])
      setScheduling(nextScheduling)
      setError(undefined)
    } catch (err) {
      if (!alive.current) return
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      if (alive.current) setLoading(false)
    }
  }, [currentCluster])

  useEffect(() => {
    alive.current = true
    setLoading(true)
    void load()
    const timer = setInterval(() => void load(), POLL_MS)
    return () => {
      alive.current = false
      clearInterval(timer)
    }
  }, [load])

  const usage = overview && overview.capacity > 0 ? overview.allocated / overview.capacity : 0


  const clusterQueues = scheduling?.kueue?.clusterQueues ?? []
  const stuckGangs = (scheduling?.volcano?.podGroups ?? []).filter((group) => !group.ready)
  const hasScheduling = clusterQueues.length > 0 || stuckGangs.length > 0

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div>
          <h1 className={styles.title}>{t('title')}</h1>
          <p className={styles.muted}>{t('description')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          {t('actions.refresh')}
        </Button>
      </header>

      {error ? (
        <Card>
          <CardContent className={styles.errorBody}>
            <p role="alert">{error}</p>
          </CardContent>
        </Card>
      ) : null}

      <div className={styles.kpis}>
        <Card>
          <CardContent className={styles.kpi}>
            <span className={styles.kpiLabel}>{t('summary.capacity')}</span>
            <span className={styles.kpiValue}>{loading && !overview ? '—' : (overview?.capacity ?? 0)}</span>
            <span className={styles.muted}>
              {t('summary.nodes', { n: overview?.nodes ?? 0, healthy: overview?.healthyNodes ?? 0 })}
            </span>
          </CardContent>
        </Card>
        <Card>
          <CardContent className={styles.kpi}>
            <span className={styles.kpiLabel}>{t('summary.allocated')}</span>
            <span className={styles.kpiValue}>{loading && !overview ? '—' : (overview?.allocated ?? 0)}</span>
            <div className={styles.bar}>
              <div
                className={`${styles.barFill} ${utilizationClass(usage)}`}
                style={{ width: `${Math.round(usage * 100)}%` }}
              />
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardContent className={styles.kpi}>
            <span className={styles.kpiLabel}>{t('summary.free')}</span>
            <span className={styles.kpiValue}>{loading && !overview ? '—' : (overview?.free ?? 0)}</span>
            <span className={styles.muted}>
              {t('summary.quarantined', { n: overview?.quarantinedNodes ?? 0 })}
            </span>
          </CardContent>
        </Card>
        <Card>
          <CardContent className={styles.kpi}>
            <span className={styles.kpiLabel}>{t('summary.pending')}</span>
            <span
              className={`${styles.kpiValue} ${(overview?.pendingGpuJobs ?? 0) > 0 ? styles.kpiWarn : ''}`}
            >
              {loading && !overview ? '—' : (overview?.pendingGpuJobs ?? 0)}
            </span>
            <span className={styles.muted}>{t('summary.pendingHint')}</span>
          </CardContent>
        </Card>
      </div>

      {!loading && nodes.length === 0 ? (
        <Card>
          <CardContent className={styles.emptyBody}>
            <p className={styles.emptyTitle}>{t('empty.title')}</p>
            <p className={styles.muted}>{t('empty.description')}</p>
          </CardContent>
        </Card>
      ) : (
        <div className={styles.nodes}>
          {nodes.map((node) => (
            <NodeCard key={node.name} node={node} />
          ))}
        </div>
      )}

      <Card>
        <CardContent className={styles.queueBody}>
          <h2 className={styles.sectionTitle}>{t('queue.title')}</h2>
          <p className={styles.muted}>{t('queue.description')}</p>
          {queued.length === 0 ? (
            <p className={styles.muted}>{t('queue.empty')}</p>
          ) : (
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>{t('queue.pod')}</th>
                  <th className={styles.numeric}>{t('queue.gpu')}</th>
                  <th>{t('queue.reason')}</th>
                  <th>{t('queue.message')}</th>
                  <th className={styles.numeric}>{t('queue.age')}</th>
                </tr>
              </thead>
              <tbody>
                {queued.map((pod) => (
                  <tr key={`${pod.namespace}/${pod.pod}`}>
                    <td>
                      <span className={styles.cellMain}>
                        {pod.workload
                          ? `${pod.workload.kind}/${pod.workload.name}`
                          : pod.pod}
                      </span>
                      <span className={styles.cellSub}>
                        {pod.namespace}
                        {pod.workload ? ` · ${pod.pod}` : ''}
                      </span>
                    </td>
                    <td className={styles.numeric}>{pod.gpu}</td>
                    <td>
                      <Badge variant="secondary" title={pod.hint}>
                        {t(reasonLabel(pod.reason))}
                      </Badge>
                    </td>
                    <td className={styles.messageCell}>{pod.message}</td>
                    <td className={styles.numeric}>{pod.age}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </CardContent>
      </Card>
      {hasScheduling ? (
        <Card>
          <CardContent>
            <div className={styles.cardTitle}>{t('scheduling.title')}</div>
            <p className={styles.cardHint}>{t('scheduling.description')}</p>
            {clusterQueues.length > 0 ? (
              <div className={styles.queueBlock}>
                <div className={styles.sectionLabel}>{t('scheduling.kueue')}</div>
                <div className={styles.chips}>
                  {clusterQueues.map((queue) => {
                    const gpu = queue.flavors
                      ?.flatMap((flavor) => flavor.resources)
                      .find((resource) => resource.name.includes('gpu'))
                    return (
                      <span key={queue.name} className={styles.chip}>
                        {queue.name}
                        <span className={styles.chipEffect}>
                          {t('scheduling.queueLine', { n: gpu?.total ?? '0', pending: queue.pending })}
                        </span>
                      </span>
                    )
                  })}
                </div>
              </div>
            ) : null}
            {stuckGangs.length > 0 ? (
              <div className={styles.queueBlock}>
                <div className={styles.sectionLabel}>{t('scheduling.gangs')}</div>
                <div className={styles.chips}>
                  {stuckGangs.slice(0, 6).map((group) => (
                    <span key={`${group.namespace}/${group.name}`} className={`${styles.chip} ${styles.chipWarn}`}>
                      {group.namespace}/{group.name}
                      <span className={styles.chipEffect}>
                        {group.running}/{group.minMember}
                        {group.phase ? ` ${group.phase}` : ''}
                      </span>
                    </span>
                  ))}
                </div>
              </div>
            ) : null}
          </CardContent>
        </Card>
      ) : null}
    </main>
  )
}