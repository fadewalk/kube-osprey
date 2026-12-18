import { useEffect, useMemo, useState } from 'react'
import { useAIChatContext } from '@/contexts/ai-chat-context'
import {
  IconAlertTriangle,
  IconChartInfographic,
  IconExternalLink,
  IconRefresh,
  IconSparkles,
  IconTerminal2,
  IconZoomIn,
  IconZoomOut,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { apiClient } from '@/lib/api-client'
import {
  getCurrentCluster,
  withCurrentClusterPath,
} from '@/lib/current-cluster'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'

interface TopologyObject {
  uid: string
  kind: string
  name: string
  namespace: string
  resource: string
  ownerUids: string[]
  createdAt: string
  placeholder?: boolean
  status?: string
  restarts?: number
  ready?: string
  health?: 'healthy' | 'warning' | 'error'
}

interface TopologyEdge {
  from: string
  to: string
  type: 'selector' | 'config' | 'storage'
}

interface TopologyResponse {
  objects: TopologyObject[]
  edges: TopologyEdge[]
  available: boolean
  truncated?: boolean
  limit?: number
}

type RelationFilter = 'all' | 'selector' | 'config' | 'storage'
type RelationKind = 'owner' | TopologyEdge['type']

const EDGE_STYLE: Record<
  TopologyEdge['type'],
  { stroke: string; dash: string }
> = {
  selector: { stroke: '#f97316', dash: '6 3' },
  config: { stroke: '#a855f7', dash: '3 3' },
  storage: { stroke: '#14b8a6', dash: '8 4' },
}

const KIND_COLOR: Record<string, string> = {
  Deployment: 'border-blue-500/50 bg-blue-500/10',
  StatefulSet: 'border-violet-500/50 bg-violet-500/10',
  DaemonSet: 'border-cyan-500/50 bg-cyan-500/10',
  ReplicaSet: 'border-zinc-400/50 bg-zinc-400/10',
  Job: 'border-amber-500/50 bg-amber-500/10',
  Pod: 'border-green-500/50 bg-green-500/10',
  Service: 'border-orange-500/50 bg-orange-500/10',
  ConfigMap: 'border-purple-500/50 bg-purple-500/10',
  Secret: 'border-rose-500/50 bg-rose-500/10',
  PersistentVolumeClaim: 'border-teal-500/50 bg-teal-500/10',
}

// Health overrides recolor the node border and add a status dot so problem
// nodes stand out regardless of their kind tint.
const HEALTH_BORDER: Record<NonNullable<TopologyObject['health']>, string> = {
  healthy: 'border-green-500/60',
  warning: 'border-amber-500/80',
  error: 'border-red-500/90',
}

const HEALTH_DOT: Record<NonNullable<TopologyObject['health']>, string> = {
  healthy: 'bg-green-500',
  warning: 'bg-amber-500',
  error: 'bg-red-500',
}

const HEALTH_BADGE: Record<NonNullable<TopologyObject['health']>, string> = {
  healthy: 'bg-green-500/15 text-green-600',
  warning: 'bg-amber-500/15 text-amber-600',
  error: 'bg-red-500/15 text-red-600',
}

// Pods restarting heavily are the common crash-loop signal; 10 is the point
// where it flips from "watch it" to "page someone".
const RESTART_ALERT_THRESHOLD = 10

const MIN_ZOOM = 0.5
const MAX_ZOOM = 1.5
const ZOOM_STEP = 0.1

function clampZoom(value: number): number {
  return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, Math.round(value * 10) / 10))
}

function resourceUrl(obj: TopologyObject): string | null {
  if (!obj.resource) {
    return null
  }
  if (obj.namespace) {
    return `/${obj.resource}/${obj.namespace}/${obj.name}`
  }
  return `/${obj.resource}/${obj.name}`
}

function isUnhealthy(obj: TopologyObject): boolean {
  return obj.health === 'warning' || obj.health === 'error'
}

interface LayoutNode {
  obj: TopologyObject
  depth: number
  x: number
  y: number
}

const NODE_W = 180
const NODE_H = 56
const COL_GAP = 70
const ROW_GAP = 22

// buildLayout assigns each object a layer by its longest owner chain within
// the visible set, then stacks layers left-to-right. Placeholder reference
// nodes (unsynced Secrets etc.) are pinned to a rightmost refs column.
function buildLayout(objects: TopologyObject[]): LayoutNode[] {
  const byUid = new Map(objects.map((o) => [o.uid, o]))
  const depthCache = new Map<string, number>()

  const depthOf = (uid: string, seen: Set<string>): number => {
    if (depthCache.has(uid)) return depthCache.get(uid)!
    if (seen.has(uid)) return 0
    seen.add(uid)
    const obj = byUid.get(uid)
    if (!obj) return 0
    let parentDepth = -1
    for (const owner of obj.ownerUids) {
      if (byUid.has(owner)) {
        parentDepth = Math.max(parentDepth, depthOf(owner, seen))
      }
    }
    const depth = parentDepth + 1
    depthCache.set(uid, depth)
    return depth
  }

  const nodes: LayoutNode[] = objects.map((obj) => ({
    obj,
    depth: depthOf(obj.uid, new Set()),
    x: 0,
    y: 0,
  }))

  const maxDepth = nodes.reduce((m, n) => Math.max(m, n.depth), 0)
  // Placeholders reference pods from anywhere in the graph; park them all in
  // one dedicated rightmost column so their edges read as "points at refs".
  const refsDepth = maxDepth + 1
  const columns: LayoutNode[][] = Array.from({ length: maxDepth + 2 }, () => [])
  // Services have no owner edges: pin them to the leftmost layer.
  for (const node of nodes) {
    if (node.obj.placeholder) {
      node.depth = refsDepth
    } else if (node.obj.kind === 'Service') {
      node.depth = node.obj.ownerUids.length > 0 ? node.depth : 0
    }
    columns[Math.min(node.depth, refsDepth)].push(node)
  }

  columns.forEach((column, depth) => {
    column.sort((a, b) => a.obj.name.localeCompare(b.obj.name))
    const x = depth * (NODE_W + COL_GAP)
    column.forEach((node, row) => {
      node.x = x
      node.y = row * (NODE_H + ROW_GAP)
    })
  })

  return nodes
}

function NodeCard({
  obj,
  selected,
  onSelect,
}: {
  obj: TopologyObject
  selected: boolean
  onSelect: (obj: TopologyObject) => void
}) {
  const border = obj.health
    ? HEALTH_BORDER[obj.health]
    : (KIND_COLOR[obj.kind] ?? 'border-zinc-400/50 bg-zinc-400/10')
  const bg = KIND_COLOR[obj.kind]?.split(' ')?.[1] ?? 'bg-zinc-400/10'
  const restarts = obj.restarts ?? 0

  return (
    <button
      type="button"
      onClick={() => onSelect(obj)}
      className={`flex h-full w-full flex-col justify-center gap-0.5 rounded-md border px-2 py-1 text-left transition-shadow hover:shadow-md ${border} ${bg} ${
        selected ? 'ring-2 ring-primary' : ''
      } ${obj.placeholder ? 'border-dashed' : ''}`}
    >
      <span className="flex items-center justify-between gap-1">
        <span className="truncate text-xs font-medium leading-4">
          {obj.name}
        </span>
        {restarts > 0 && (
          <span
            className={`shrink-0 rounded px-1 text-[10px] font-semibold leading-4 tabular-nums ${
              restarts >= RESTART_ALERT_THRESHOLD
                ? 'bg-red-500/20 text-red-600'
                : 'bg-amber-500/20 text-amber-600'
            }`}
          >
            ↻ {restarts}
          </span>
        )}
      </span>
      <span className="flex items-center gap-1 text-[10px] leading-3 text-muted-foreground">
        {obj.health && (
          <span
            className={`inline-block size-1.5 shrink-0 rounded-full ${HEALTH_DOT[obj.health]}`}
            aria-label={obj.health}
          />
        )}
        <span className="shrink-0">{obj.kind}</span>
        {obj.status && (
          <span className="truncate" title={obj.status}>
            · {obj.status}
          </span>
        )}
      </span>
    </button>
  )
}

function TopologyGraph({
  objects,
  relations,
  relationFilter,
  zoom,
  selectedUid,
  onSelectNode,
}: {
  objects: TopologyObject[]
  relations: TopologyEdge[]
  relationFilter: RelationFilter
  zoom: number
  selectedUid: string | null
  onSelectNode: (obj: TopologyObject) => void
}) {
  const { t } = useTranslation()
  const nodes = useMemo(() => buildLayout(objects), [objects])
  const byUid = useMemo(
    () => new Map(nodes.map((n) => [n.obj.uid, n])),
    [nodes]
  )

  const height = nodes.reduce((m, n) => Math.max(m, n.y + NODE_H), 0) + 40
  const width = nodes.reduce((m, n) => Math.max(m, n.x + NODE_W), 0) + 40

  const edges = useMemo(() => {
    const out: { from: LayoutNode; to: LayoutNode }[] = []
    for (const node of nodes) {
      for (const owner of node.obj.ownerUids) {
        const parent = byUid.get(owner)
        if (parent) {
          out.push({ from: parent, to: node })
        }
      }
    }
    return out
  }, [nodes, byUid])

  const relationEdges = useMemo(() => {
    const out: {
      from: LayoutNode
      to: LayoutNode
      type: TopologyEdge['type']
    }[] = []
    for (const rel of relations) {
      if (relationFilter !== 'all' && rel.type !== relationFilter) {
        continue
      }
      const from = byUid.get(rel.from)
      const to = byUid.get(rel.to)
      if (from && to) {
        out.push({ from, to, type: rel.type })
      }
    }
    return out
  }, [relations, relationFilter, byUid])

  if (nodes.length === 0) {
    return (
      <div className="flex items-center justify-center rounded-lg border p-10 text-sm text-muted-foreground">
        {t('topology.empty', 'No objects to display in this namespace.')}
      </div>
    )
  }

  return (
    <div className="overflow-auto rounded-lg border bg-muted/20 p-4">
      {/* Sized wrapper keeps the scrollbar in sync with the scaled canvas. */}
      <div style={{ width: width * zoom, height: height * zoom }}>
        <svg
          width={width}
          height={height}
          style={{
            transform: `scale(${zoom})`,
            transformOrigin: 'top left',
          }}
        >
          {edges.map((edge, i) => {
            const x1 = edge.from.x + NODE_W
            const y1 = edge.from.y + NODE_H / 2
            const x2 = edge.to.x
            const y2 = edge.to.y + NODE_H / 2
            const mid = (x1 + x2) / 2
            return (
              <path
                key={i}
                d={`M ${x1} ${y1} C ${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`}
                fill="none"
                stroke="currentColor"
                className="text-zinc-400/60"
                strokeWidth={1.5}
              />
            )
          })}
          {relationEdges.map((edge, i) => {
            const x1 = edge.from.x + NODE_W
            const y1 = edge.from.y + NODE_H / 2
            const x2 = edge.to.x
            const y2 = edge.to.y + NODE_H / 2
            const mid = (x1 + x2) / 2
            const style = EDGE_STYLE[edge.type]
            return (
              <path
                key={`rel-${i}`}
                d={`M ${x1} ${y1} C ${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`}
                fill="none"
                stroke={style.stroke}
                strokeDasharray={style.dash}
                strokeWidth={1.5}
                opacity={0.75}
              />
            )
          })}
          {nodes.map((node) => (
            <foreignObject
              key={node.obj.uid}
              x={node.x}
              y={node.y}
              width={NODE_W}
              height={NODE_H}
            >
              <NodeCard
                obj={node.obj}
                selected={selectedUid === node.obj.uid}
                onSelect={onSelectNode}
              />
            </foreignObject>
          ))}
        </svg>
      </div>
    </div>
  )
}

function relationLabelKey(rel: RelationKind): string {
  switch (rel) {
    case 'owner':
      return 'topology.relations.owner'
    case 'selector':
      return 'topology.relations.selector'
    case 'config':
      return 'topology.relations.config'
    case 'storage':
      return 'topology.relations.storage'
  }
}

function NodeTroubleshootingSheet({
  obj,
  objects,
  relations,
  onClose,
  onSelectNode,
}: {
  obj: TopologyObject | null
  objects: TopologyObject[]
  relations: TopologyEdge[]
  onClose: () => void
  onSelectNode: (obj: TopologyObject) => void
}) {
  const { t } = useTranslation()
  const { openChatWithPrompt } = useAIChatContext()

  const neighbors = useMemo(() => {
    const upstream: { obj: TopologyObject; rel: RelationKind }[] = []
    const downstream: { obj: TopologyObject; rel: RelationKind }[] = []
    if (!obj) {
      return { upstream, downstream }
    }
    const byUid = new Map(objects.map((o) => [o.uid, o]))
    const seen = new Set<string>()
    const push = (
      list: { obj: TopologyObject; rel: RelationKind }[],
      target: TopologyObject | undefined,
      rel: RelationKind
    ) => {
      if (!target || target.uid === obj.uid) {
        return
      }
      const key = `${target.uid}|${rel}`
      if (seen.has(key)) {
        return
      }
      seen.add(key)
      list.push({ obj: target, rel })
    }
    for (const uid of obj.ownerUids) {
      push(upstream, byUid.get(uid), 'owner')
    }
    for (const other of objects) {
      if (other.ownerUids.includes(obj.uid)) {
        push(downstream, other, 'owner')
      }
    }
    for (const edge of relations) {
      if (edge.from === obj.uid) {
        push(downstream, byUid.get(edge.to), edge.type)
      } else if (edge.to === obj.uid) {
        push(upstream, byUid.get(edge.from), edge.type)
      }
    }
    return { upstream, downstream }
  }, [obj, objects, relations])

  if (!obj) {
    return null
  }

  const url = resourceUrl(obj)
  const isPod = obj.kind === 'Pod' || obj.resource === 'pods'

  const diagnoseWithAI = () => {
    const parts = [
      `Diagnose the Kubernetes ${obj.kind} "${obj.namespace ? `${obj.namespace}/` : ''}${obj.name}".`,
    ]
    if (obj.status) {
      parts.push(`Current status: ${obj.status}.`)
    }
    if (obj.ready) {
      parts.push(`Ready: ${obj.ready}.`)
    }
    if (obj.restarts) {
      parts.push(`Container restarts: ${obj.restarts}.`)
    }
    parts.push(
      'Analyze the likely root cause and provide concrete troubleshooting steps.'
    )
    openChatWithPrompt(parts.join(' '), { autoSend: true })
  }

  const detailRows: { label: string; value: string }[] = [
    { label: t('common.fields.kind', 'Kind'), value: obj.kind },
    {
      label: t('common.fields.namespace', 'Namespace'),
      value: obj.namespace || '-',
    },
    { label: t('common.fields.name', 'Name'), value: obj.name },
    { label: t('common.fields.status', 'Status'), value: obj.status || '-' },
    { label: t('topology.ready', 'Ready'), value: obj.ready || '-' },
    {
      label: t('topology.restarts', 'Restarts'),
      value: obj.restarts !== undefined ? String(obj.restarts) : '-',
    },
  ]

  const renderNeighborList = (
    title: string,
    list: { obj: TopologyObject; rel: RelationKind }[]
  ) => (
    <div className="space-y-1.5">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {title}
      </h3>
      {list.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('topology.sheet.noRelations', 'None')}
        </p>
      ) : (
        <ul className="space-y-1">
          {list.map((item) => (
            <li key={`${item.obj.uid}-${item.rel}`}>
              <button
                type="button"
                onClick={() => onSelectNode(item.obj)}
                className="flex w-full items-center justify-between gap-2 rounded-md border px-2 py-1.5 text-left text-sm transition-colors hover:bg-muted"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <span className="shrink-0 text-[10px] text-muted-foreground">
                    {item.obj.kind}
                  </span>
                  <span className="truncate font-medium">{item.obj.name}</span>
                  {isUnhealthy(item.obj) && (
                    <span
                      className={`inline-block size-1.5 shrink-0 rounded-full ${HEALTH_DOT[item.obj.health!]}`}
                    />
                  )}
                </span>
                <span className="shrink-0 text-[10px] text-muted-foreground">
                  {t(relationLabelKey(item.rel))}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )

  return (
    <Sheet open={!!obj} onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        side="right"
        className="flex w-full flex-col gap-0 overflow-y-auto sm:max-w-md"
      >
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2 break-all pr-6">
            {obj.health && (
              <span
                className={`inline-block size-2 shrink-0 rounded-full ${HEALTH_DOT[obj.health]}`}
              />
            )}
            {obj.name}
          </SheetTitle>
          <SheetDescription>
            {obj.kind}
            {obj.namespace ? ` · ${obj.namespace}` : ''}
            {obj.placeholder
              ? ` · ${t('topology.sheet.placeholder', 'unsynced reference')}`
              : ''}
          </SheetDescription>
        </SheetHeader>

        <div className="space-y-5 px-4 pb-6">
          {obj.health && (
            <span
              className={`inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium ${HEALTH_BADGE[obj.health]}`}
            >
              {t(`topology.health.${obj.health}`, obj.health)}
            </span>
          )}

          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
            {detailRows.map((row) => (
              <div
                key={row.label}
                className="col-span-2 grid grid-cols-subgrid"
              >
                <dt className="text-muted-foreground">{row.label}</dt>
                <dd className="break-all font-medium tabular-nums">
                  {row.value}
                </dd>
              </div>
            ))}
          </dl>

          <div className="flex flex-wrap gap-2">
            {url && (
              <Button asChild size="sm">
                <Link to={url}>
                  <IconExternalLink className="size-4" />
                  {t('topology.sheet.openResource', 'Open resource')}
                </Link>
              </Button>
            )}
            {isPod && (
              <Button asChild size="sm" variant="outline">
                <Link
                  to={`/logs?namespace=${encodeURIComponent(obj.namespace)}&pod=${encodeURIComponent(obj.name)}`}
                >
                  <IconTerminal2 className="size-4" />
                  {t('topology.sheet.viewLogs', 'View pod logs')}
                </Link>
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={diagnoseWithAI}>
              <IconSparkles className="size-4" />
              {t('topology.sheet.aiDiagnose', 'AI diagnose')}
            </Button>
          </div>

          {renderNeighborList(
            t('topology.sheet.upstream', 'Upstream (dependencies)'),
            neighbors.upstream
          )}
          {renderNeighborList(
            t('topology.sheet.downstream', 'Downstream (dependents)'),
            neighbors.downstream
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

export function TopologyPage() {
  const { t } = useTranslation()
  const [namespace, setNamespace] = useState<string>('default')
  const [relationFilter, setRelationFilter] = useState<RelationFilter>('all')
  const [unhealthyOnly, setUnhealthyOnly] = useState(false)
  const [zoom, setZoom] = useState(1)
  const [selectedUid, setSelectedUid] = useState<string | null>(null)
  const cluster = getCurrentCluster()

  const { data: namespaces } = useQuery({
    queryKey: ['namespaces', cluster],
    queryFn: async () => {
      const resp = await apiClient.get<{
        items: { metadata: { name: string } }[]
      }>(withCurrentClusterPath('/namespaces', cluster))
      return resp.items.map((i) => i.metadata.name).sort()
    },
  })

  const { data, isLoading, refetch } = useQuery({
    queryKey: ['topology', cluster, namespace],
    queryFn: async (): Promise<TopologyResponse> => {
      const path = withCurrentClusterPath(
        `/topology?namespace=${encodeURIComponent(namespace)}`,
        cluster
      )
      return apiClient.get<TopologyResponse>(path)
    },
    refetchInterval: 30000,
  })

  const [tick, setTick] = useState(0)
  useEffect(() => {
    const timer = setInterval(() => setTick((v) => v + 1), 60000)
    return () => clearInterval(timer)
  }, [])

  const visibleObjects = useMemo(() => {
    const objects = data?.objects ?? []
    if (!unhealthyOnly) {
      return objects
    }
    return objects.filter(isUnhealthy)
  }, [data, unhealthyOnly])

  const selected = useMemo(
    () => (data?.objects ?? []).find((o) => o.uid === selectedUid) ?? null,
    [data, selectedUid]
  )

  const selectNode = (obj: TopologyObject) => setSelectedUid(obj.uid)

  return (
    <div className="space-y-4 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <IconChartInfographic className="size-5" />
          <h1 className="text-lg font-bold">
            {t('topology.title', 'Topology')}
          </h1>
          {data && !data.available && (
            <Badge variant="outline" className="bg-amber-500/15 text-amber-600">
              {t(
                'topology.syncUnavailable',
                'Sync engine data unavailable — enable it in Settings → General'
              )}
            </Badge>
          )}
        </div>
        <div className="flex items-center gap-2">
          <Select value={namespace} onValueChange={setNamespace}>
            <SelectTrigger className="w-52">
              <SelectValue
                placeholder={t('common.fields.namespace', 'Namespace')}
              />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="_all">
                {t('topology.allNamespaces', 'All namespaces')}
              </SelectItem>
              {(namespaces ?? ['default']).map((ns) => (
                <SelectItem key={ns} value={ns}>
                  {ns}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button variant="outline" size="icon" onClick={() => refetch()}>
            <IconRefresh className="size-4" />
          </Button>
        </div>
      </div>

      <p className="text-xs text-muted-foreground" key={tick}>
        {t(
          'topology.hint',
          'Ownership graph from the sync engine: workloads point to their ReplicaSets and pods. Click a node to open the resource.'
        )}
      </p>

      {data?.truncated && (
        <div
          role="alert"
          className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-sm text-amber-700 dark:text-amber-400"
        >
          <IconAlertTriangle className="mt-0.5 size-4 shrink-0" />
          <span>
            {t(
              'topology.truncated',
              'Result truncated at {{limit}} objects — pick a single namespace to see the complete graph.',
              { limit: data.limit ?? 0 }
            )}
          </span>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
          <span className="flex items-center gap-1">
            <span className="inline-block h-0.5 w-6 bg-zinc-400" />
            {t('topology.relations.owner', 'Ownership')}
          </span>
          <span className="flex items-center gap-1">
            <span
              className="inline-block h-0.5 w-6"
              style={{
                background: `repeating-linear-gradient(90deg, ${EDGE_STYLE.selector.stroke} 0 6px, transparent 6px 9px)`,
              }}
            />
            {t('topology.relations.selector', 'Service selector')}
          </span>
          <span className="flex items-center gap-1">
            <span
              className="inline-block h-0.5 w-6"
              style={{
                background: `repeating-linear-gradient(90deg, ${EDGE_STYLE.config.stroke} 0 3px, transparent 3px 6px)`,
              }}
            />
            {t('topology.relations.config', 'Config / env reference')}
          </span>
          <span className="flex items-center gap-1">
            <span
              className="inline-block h-0.5 w-6"
              style={{
                background: `repeating-linear-gradient(90deg, ${EDGE_STYLE.storage.stroke} 0 8px, transparent 8px 12px)`,
              }}
            />
            {t('topology.relations.storage', 'Volume claim')}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <Switch
              checked={unhealthyOnly}
              onCheckedChange={setUnhealthyOnly}
              aria-label={t('topology.unhealthyOnly', 'Unhealthy only')}
            />
            {t('topology.unhealthyOnly', 'Unhealthy only')}
          </label>
          <Select
            value={relationFilter}
            onValueChange={(v) => setRelationFilter(v as RelationFilter)}
          >
            <SelectTrigger className="w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('topology.relations.all')}</SelectItem>
              <SelectItem value="selector">
                {t('topology.relations.selector')}
              </SelectItem>
              <SelectItem value="config">
                {t('topology.relations.config')}
              </SelectItem>
              <SelectItem value="storage">
                {t('topology.relations.storage')}
              </SelectItem>
            </SelectContent>
          </Select>
          <div className="flex items-center gap-1">
            <Button
              variant="outline"
              size="icon"
              onClick={() => setZoom((z) => clampZoom(z - ZOOM_STEP))}
              disabled={zoom <= MIN_ZOOM}
              aria-label={t('topology.zoomOut', 'Zoom out')}
            >
              <IconZoomOut className="size-4" />
            </Button>
            <span className="w-11 text-center text-xs tabular-nums">
              {Math.round(zoom * 100)}%
            </span>
            <Button
              variant="outline"
              size="icon"
              onClick={() => setZoom((z) => clampZoom(z + ZOOM_STEP))}
              disabled={zoom >= MAX_ZOOM}
              aria-label={t('topology.zoomIn', 'Zoom in')}
            >
              <IconZoomIn className="size-4" />
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setZoom(1)}
              disabled={zoom === 1}
            >
              {t('topology.zoomReset', 'Reset')}
            </Button>
          </div>
        </div>
      </div>

      {isLoading ? (
        <div className="flex items-center justify-center rounded-lg border p-10 text-sm text-muted-foreground">
          Loading...
        </div>
      ) : (
        data && (
          <>
            {visibleObjects.length === 0 && data.objects.length > 0 ? (
              <div className="flex items-center justify-center rounded-lg border p-10 text-sm text-muted-foreground">
                {t('topology.allHealthy', 'No unhealthy objects in this view.')}
              </div>
            ) : (
              <TopologyGraph
                objects={visibleObjects}
                relations={data.edges ?? []}
                relationFilter={relationFilter}
                zoom={zoom}
                selectedUid={selectedUid}
                onSelectNode={selectNode}
              />
            )}
            <NodeTroubleshootingSheet
              obj={selected}
              objects={data.objects ?? []}
              relations={data.edges ?? []}
              onClose={() => setSelectedUid(null)}
              onSelectNode={selectNode}
            />
          </>
        )
      )}
    </div>
  )
}
