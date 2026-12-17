import { useMemo, useState } from 'react'
import {
  IconAlertTriangle,
  IconRefresh,
  IconTopologyBus,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { apiClient } from '@/lib/api-client'
import { useCluster } from '@/hooks/use-cluster'
import { usePageTitle } from '@/hooks/use-page-title'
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

interface Taint {
  key: string
  value?: string
  effect: string
}

interface KarmadaCluster {
  name: string
  syncMode?: string
  kubernetesVersion?: string
  ready: string
  readyReason?: string
  readyMessage?: string
  lastTransitionTime?: string
  totalNodes: number
  readyNodes: number
  taints?: Taint[]
  age?: string
}

interface BindingCluster {
  cluster: string
  applied: boolean
  appliedMessage?: string
}

interface KarmadaBinding {
  kind: string
  namespace?: string
  name: string
  resourceApiVersion?: string
  resourceKind: string
  resourceName: string
  resourceNamespace?: string
  scheduled: boolean
  fullyApplied: boolean
  state: string
  stateMessage?: string
  clusters: BindingCluster[]
  age?: string
}

interface KarmadaWork {
  namespace: string
  name: string
  bindingName?: string
  bindingNamespace?: string
  manifests: number
  applied: boolean
  available: boolean
  message?: string
  age?: string
}

interface KarmadaReport {
  available: boolean
  version?: string
  summary: {
    clusters: number
    readyClusters: number
    bindings: number
    unappliedBindings: number
    works: number
  }
  clusters: KarmadaCluster[]
  bindings: KarmadaBinding[]
  works: KarmadaWork[]
  bindingsTruncated?: boolean
  worksTruncated?: boolean
  notes?: string[]
}

const EMPTY_CLUSTERS: KarmadaCluster[] = []
const EMPTY_BINDINGS: KarmadaBinding[] = []
const EMPTY_WORKS: KarmadaWork[] = []

const READY_BADGE: Record<string, string> = {
  True: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  False: 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400',
  Unknown:
    'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400',
}

const STATE_BADGE: Record<string, string> = {
  Applied:
    'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  Applying: 'border-sky-500/30 bg-sky-500/10 text-sky-700 dark:text-sky-400',
  Pending:
    'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400',
  Failed: 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-400',
}

const CLUSTER_CHIP_TONE = {
  applied:
    'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400',
  pending:
    'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400',
}

function readyLabelKey(ready: string) {
  if (ready === 'True') return 'karmada.clusters.ready'
  if (ready === 'False') return 'karmada.clusters.notReady'
  return 'karmada.clusters.unknown'
}

function stateLabelKey(state: string) {
  switch (state) {
    case 'Pending':
      return 'karmada.bindings.statePending'
    case 'Failed':
      return 'karmada.bindings.stateFailed'
    case 'Applying':
      return 'karmada.bindings.stateApplying'
    default:
      return 'karmada.bindings.stateApplied'
  }
}

function ClusterCard({ cluster }: { cluster: KarmadaCluster }) {
  const { t } = useTranslation()
  const ready = cluster.ready || 'Unknown'
  return (
    <div className="bg-card flex flex-col gap-3 rounded-xl border p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h3 className="truncate text-base font-semibold">{cluster.name}</h3>
          <p className="text-muted-foreground mt-0.5 text-xs">
            {cluster.readyReason || t(readyLabelKey(ready), ready)}
            {cluster.readyMessage ? ` · ${cluster.readyMessage}` : ''}
          </p>
        </div>
        <Badge
          variant="outline"
          className={`shrink-0 text-[11px] ${READY_BADGE[ready] ?? READY_BADGE.Unknown}`}
        >
          {t(readyLabelKey(ready), ready)}
        </Badge>
      </div>

      <div className="text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        {cluster.syncMode && (
          <span>
            {t('karmada.clusters.syncMode', 'Sync mode')}:{' '}
            <span className="text-foreground font-mono">
              {cluster.syncMode}
            </span>
          </span>
        )}
        {cluster.kubernetesVersion && (
          <span className="font-mono">{cluster.kubernetesVersion}</span>
        )}
        <span>
          {t('karmada.clusters.nodes', 'Nodes')}:{' '}
          <span className="text-foreground tabular-nums">
            {t('karmada.clusters.nodesValue', {
              ready: cluster.readyNodes,
              total: cluster.totalNodes,
              defaultValue: '{{ready}}/{{total}} ready',
            })}
          </span>
        </span>
        {cluster.age && (
          <span className="text-[11px]">
            {t('karmada.clusters.age', {
              age: cluster.age,
              defaultValue: '{{age}} old',
            })}
          </span>
        )}
      </div>

      {cluster.taints && cluster.taints.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {cluster.taints.map((taint) => (
            <Badge
              key={`${taint.key}-${taint.effect}`}
              variant="outline"
              className="border-amber-500/30 bg-amber-500/10 font-mono text-[11px] text-amber-700 dark:text-amber-400"
              title={`${taint.key}${taint.value ? `=${taint.value}` : ''}:${taint.effect}`}
            >
              {taint.key}
              {taint.value ? `=${taint.value}` : ''}:{taint.effect}
            </Badge>
          ))}
        </div>
      )}
    </div>
  )
}

export function KarmadaPage() {
  const { t } = useTranslation()
  usePageTitle(t('nav.karmada', 'Karmada'))
  const { currentCluster } = useCluster()
  const [filter, setFilter] = useState('')

  const query = useQuery({
    queryKey: ['karmada', 'overview', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<KarmadaReport>('/karmada/overview', { signal }),
    enabled: !!currentCluster,
    refetchInterval: 30_000,
  })

  const data = query.data
  const clusters = data?.clusters ?? EMPTY_CLUSTERS
  const bindings = data?.bindings ?? EMPTY_BINDINGS
  const works = data?.works ?? EMPTY_WORKS

  const filteredBindings = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return bindings
    return bindings.filter((binding) =>
      [
        binding.resourceKind,
        binding.resourceName,
        binding.resourceNamespace,
        binding.kind,
        binding.namespace,
        binding.name,
        ...(binding.clusters ?? []).map((cluster) => cluster.cluster),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q)
    )
  }, [bindings, filter])

  const loading = query.isLoading && !data

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <IconTopologyBus className="text-muted-foreground h-5 w-5" />
            <h1 className="text-xl font-semibold">
              {t('karmada.title', 'Karmada')}
            </h1>
          </div>
          <p className="text-muted-foreground mt-1 text-sm">
            {t(
              'karmada.description',
              'Read-only view of Karmada control-plane objects in this cluster: member cluster health, resource propagation and work status.'
            )}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={() => query.refetch()}>
          <IconRefresh className="h-4 w-4" />
          {t('common.actions.refresh')}
        </Button>
      </div>

      {query.isError && (
        <Card>
          <CardContent
            className="text-destructive px-4 py-4 text-sm"
            role="alert"
          >
            {t('karmada.refreshError', 'Failed to load the Karmada view.')}:{' '}
            {(query.error as Error)?.message}
          </CardContent>
        </Card>
      )}

      {loading && (
        <p className="text-muted-foreground py-10 text-center text-sm">
          {t('karmada.loading', 'Loading Karmada objects...')}
        </p>
      )}

      {data && !data.available && (
        <Card>
          <CardContent className="flex flex-col items-center gap-2 px-4 py-10 text-center">
            <IconTopologyBus className="text-muted-foreground h-8 w-8" />
            <p className="text-sm font-medium">
              {t(
                'karmada.notInstalled.title',
                'Karmada is not installed in this cluster'
              )}
            </p>
            <p className="text-muted-foreground max-w-lg text-xs">
              {t(
                'karmada.notInstalled.description',
                'The cluster.karmada.io Cluster resource was not found. Select the cluster running the Karmada control plane, or install Karmada first.'
              )}
            </p>
            {data.notes && data.notes.length > 0 && (
              <ul className="text-muted-foreground mt-1 space-y-1 text-left font-mono text-[11px]">
                {data.notes.map((note) => (
                  <li key={note}>{note}</li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      )}

      {data?.available && (
        <>
          {data.notes && data.notes.length > 0 && (
            <Card className="border-amber-500/30">
              <CardContent className="flex items-start gap-2 px-4 py-3 text-xs text-amber-700 dark:text-amber-400">
                <IconAlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                <ul className="space-y-1">
                  {data.notes.map((note) => (
                    <li key={note}>{note}</li>
                  ))}
                </ul>
              </CardContent>
            </Card>
          )}

          <div className="grid gap-3 sm:grid-cols-3">
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-muted-foreground text-xs">
                  {t('karmada.summary.clusters', 'Member clusters')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {data.summary.clusters}
                </p>
                <p className="text-muted-foreground mt-1 text-xs">
                  {t('karmada.summary.readyClusters', {
                    n: data.summary.readyClusters,
                    total: data.summary.clusters,
                    defaultValue: '{{n}} of {{total}} ready',
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-muted-foreground text-xs">
                  {t('karmada.summary.bindings', 'Resource bindings')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {data.summary.bindings}
                </p>
                <p
                  className={`mt-1 text-xs ${
                    data.summary.unappliedBindings > 0
                      ? 'text-amber-600 dark:text-amber-400'
                      : 'text-muted-foreground'
                  }`}
                >
                  {t('karmada.summary.unapplied', {
                    n: data.summary.unappliedBindings,
                    defaultValue: '{{n}} not fully applied',
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardContent className="px-4 py-4">
                <p className="text-muted-foreground text-xs">
                  {t('karmada.summary.works', 'Work objects')}
                </p>
                <p className="mt-1 text-2xl font-semibold tabular-nums">
                  {data.summary.works}
                </p>
                <p className="text-muted-foreground mt-1 text-xs">
                  {t(
                    'karmada.summary.worksHint',
                    'Execution units per member cluster'
                  )}
                </p>
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">
                {t('karmada.clusters.title', 'Member clusters')}
              </CardTitle>
              <p className="text-muted-foreground text-xs">
                {t(
                  'karmada.clusters.description',
                  'Ready condition, sync mode, node summary and taints from each Karmada Cluster object.'
                )}
              </p>
            </CardHeader>
            <CardContent>
              {clusters.length === 0 ? (
                <p className="text-muted-foreground py-4 text-xs">
                  {t(
                    'karmada.clusters.empty',
                    'No member clusters registered.'
                  )}
                </p>
              ) : (
                <div className="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
                  {clusters.map((cluster) => (
                    <ClusterCard key={cluster.name} cluster={cluster} />
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <CardTitle className="text-sm">
                    {t('karmada.bindings.title', 'Resource propagation')}
                  </CardTitle>
                  <p className="text-muted-foreground mt-1 text-xs">
                    {t(
                      'karmada.bindings.description',
                      'Where each ResourceBinding or ClusterResourceBinding placed a resource template, and the per-cluster apply status.'
                    )}
                  </p>
                </div>
                <div className="relative w-64">
                  <Input
                    value={filter}
                    onChange={(event) => setFilter(event.target.value)}
                    placeholder={t(
                      'karmada.bindings.filter',
                      'Filter by resource, namespace or cluster'
                    )}
                    className="h-8 text-xs"
                  />
                </div>
              </div>
            </CardHeader>
            <CardContent>
              {bindings.length === 0 ? (
                <p className="text-muted-foreground py-4 text-xs">
                  {t('karmada.bindings.empty', 'No ResourceBinding objects.')}
                </p>
              ) : filteredBindings.length === 0 ? (
                <p className="text-muted-foreground py-4 text-xs">
                  {t(
                    'karmada.bindings.noMatch',
                    'No bindings match the filter.'
                  )}
                </p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>
                        {t('karmada.bindings.workload', 'Resource')}
                      </TableHead>
                      <TableHead>
                        {t('karmada.bindings.distribution', 'Target clusters')}
                      </TableHead>
                      <TableHead>
                        {t('karmada.bindings.state', 'State')}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredBindings.map((binding) => (
                      <TableRow
                        key={`${binding.kind}-${binding.namespace ?? ''}-${binding.name}`}
                      >
                        <TableCell>
                          <div className="font-mono text-xs">
                            {binding.resourceKind}/{binding.resourceName}
                          </div>
                          <div className="text-muted-foreground mt-0.5 text-[11px]">
                            {binding.resourceNamespace ||
                              t(
                                'karmada.bindings.scopeCluster',
                                'cluster-scoped'
                              )}{' '}
                            · {binding.kind}
                            {binding.namespace
                              ? ` ${binding.namespace}/${binding.name}`
                              : ''}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-wrap gap-1.5">
                            {(binding.clusters ?? []).length === 0 ? (
                              <span className="text-muted-foreground text-xs">
                                —
                              </span>
                            ) : (
                              (binding.clusters ?? []).map((cluster) => (
                                <span
                                  key={cluster.cluster}
                                  title={
                                    cluster.appliedMessage ||
                                    (cluster.applied
                                      ? t('karmada.bindings.applied', 'Applied')
                                      : t(
                                          'karmada.bindings.notApplied',
                                          'Not applied'
                                        ))
                                  }
                                  className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] ${
                                    cluster.applied
                                      ? CLUSTER_CHIP_TONE.applied
                                      : CLUSTER_CHIP_TONE.pending
                                  }`}
                                >
                                  <span className="size-1.5 rounded-full bg-current" />
                                  {cluster.cluster}
                                </span>
                              ))
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant="outline"
                            className={`text-[11px] ${STATE_BADGE[binding.state] ?? ''}`}
                            title={binding.stateMessage}
                          >
                            {t(stateLabelKey(binding.state), binding.state)}
                          </Badge>
                          {binding.stateMessage && (
                            <p
                              className="text-muted-foreground mt-1 max-w-56 truncate text-[11px]"
                              title={binding.stateMessage}
                            >
                              {binding.stateMessage}
                            </p>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
              {data.bindingsTruncated && (
                <p className="text-muted-foreground mt-2 text-[11px]">
                  {t('karmada.bindings.truncated', {
                    n: bindings.length,
                    defaultValue: 'Showing the first {{n}} bindings.',
                  })}
                </p>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">
                {t('karmada.works.title', 'Work objects')}
              </CardTitle>
              <p className="text-muted-foreground text-xs">
                {t(
                  'karmada.works.description',
                  'Execution units Karmada hands to member clusters, with their Applied and Available conditions.'
                )}
              </p>
            </CardHeader>
            <CardContent>
              {works.length === 0 ? (
                <p className="text-muted-foreground py-4 text-xs">
                  {t('karmada.works.empty', 'No Work objects.')}
                </p>
              ) : (
                <div className="max-h-[28rem] overflow-y-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>{t('karmada.works.name', 'Work')}</TableHead>
                        <TableHead>
                          {t('karmada.works.binding', 'Source ResourceBinding')}
                        </TableHead>
                        <TableHead>
                          {t('karmada.works.manifests', 'Manifests')}
                        </TableHead>
                        <TableHead>
                          {t('karmada.works.phase', 'Status')}
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {works.map((work) => (
                        <TableRow key={`${work.namespace}/${work.name}`}>
                          <TableCell>
                            <div className="font-mono text-xs">
                              {work.namespace}/{work.name}
                            </div>
                            {work.age && (
                              <div className="text-muted-foreground mt-0.5 text-[11px]">
                                {t('karmada.works.age', {
                                  age: work.age,
                                  defaultValue: '{{age}} old',
                                })}
                              </div>
                            )}
                          </TableCell>
                          <TableCell>
                            <span className="font-mono text-xs">
                              {work.bindingName
                                ? `${work.bindingNamespace ? `${work.bindingNamespace}/` : ''}${work.bindingName}`
                                : '—'}
                            </span>
                          </TableCell>
                          <TableCell className="text-xs tabular-nums">
                            {work.manifests}
                          </TableCell>
                          <TableCell>
                            <div className="flex flex-wrap items-center gap-1.5">
                              <Badge
                                variant="outline"
                                className={`text-[11px] ${
                                  work.applied
                                    ? STATE_BADGE.Applied
                                    : STATE_BADGE.Pending
                                }`}
                              >
                                {t('karmada.works.applied', 'Applied')}
                              </Badge>
                              <Badge
                                variant="outline"
                                className={`text-[11px] ${
                                  work.available
                                    ? STATE_BADGE.Applied
                                    : STATE_BADGE.Pending
                                }`}
                              >
                                {t('karmada.works.available', 'Available')}
                              </Badge>
                              {work.message && (
                                <span
                                  className="text-muted-foreground max-w-56 truncate text-[11px]"
                                  title={work.message}
                                >
                                  {work.message}
                                </span>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
              {data.worksTruncated && (
                <p className="text-muted-foreground mt-2 text-[11px]">
                  {t('karmada.works.truncated', {
                    n: works.length,
                    defaultValue: 'Showing the first {{n}} works.',
                  })}
                </p>
              )}
            </CardContent>
          </Card>
        </>
      )}
    </div>
  )
}
