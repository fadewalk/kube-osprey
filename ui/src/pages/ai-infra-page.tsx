import { useMemo, useState, type ReactNode } from 'react'
import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCircleDashed,
  IconCpu,
  IconExternalLink,
  IconMap,
  IconRefresh,
  IconSearch,
  IconSparkles,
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

interface Component {
  id: string
  name: string
  layer: string
  tags: string[]
  rel: string
  org: string
  description: string
  why?: string
  hot: boolean
  link?: string
  linkText?: string
  doc?: string
  docText?: string
}

interface Evidence {
  kind: string
  namespace?: string
  name: string
  detail?: string
}

interface ComponentStatus extends Component {
  status: 'detected' | 'not_found' | 'unknown'
  health: 'healthy' | 'degraded' | 'unknown'
  evidence?: Evidence[]
  detectionHint?: string
}

interface LayerStatus {
  id: string
  name: string
  description: string
  topicUrl: string
  topicLabel: string
  extraUrl?: string
  extraLabel?: string
  components: ComponentStatus[]
  total: number
  detected: number
  hotTotal: number
  hotDetected: number
}

interface StackReport {
  catalogVersion: string
  atlasUrl: string
  cluster: string
  scannedAt: string
  partial: boolean
  notes?: string[]
  summary: {
    total: number
    detected: number
    notFound: number
    unknown: number
    hotTotal: number
    hotDetected: number
    layersCovered: number
    gpuNodes: number
    nodes: number
    workloads: number
    crds: number
    gpuResources: number
  }
  layers: LayerStatus[]
  recommendations: {
    layer: string
    layerName: string
    title: string
    detail: string
    missing: string[]
    componentIds: string[]
    topicUrl: string
  }[]
}

type StatusFilter = 'all' | 'detected' | 'not_found' | 'unknown'

function statusLabelKey(status: ComponentStatus['status']) {
  if (status === 'detected') return 'aiInfra.status.detected'
  if (status === 'not_found') return 'aiInfra.status.notFound'
  return 'aiInfra.status.unknown'
}

function statusBadgeClass(status: ComponentStatus['status']) {
  if (status === 'detected') {
    return 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
  }
  if (status === 'not_found') {
    return 'border-amber-500/30 bg-amber-500/10 text-amber-700 dark:text-amber-400'
  }
  return 'border-muted-foreground/30 bg-muted/40 text-muted-foreground'
}

function StatusIcon({ status }: { status: ComponentStatus['status'] }) {
  if (status === 'detected') return <IconCircleCheck className="h-3.5 w-3.5" />
  if (status === 'not_found') return <IconCircleDashed className="h-3.5 w-3.5" />
  return <IconAlertTriangle className="h-3.5 w-3.5" />
}

function ExternalLink({
  href,
  children,
}: {
  href: string
  children: ReactNode
}) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="inline-flex items-center gap-1 whitespace-nowrap text-xs font-medium text-primary hover:underline"
    >
      {children}
      <IconExternalLink className="h-3 w-3" />
    </a>
  )
}

function ComponentCard({ component, topicUrl }: { component: ComponentStatus; topicUrl: string }) {
  const { t, i18n } = useTranslation()
  const isZh = i18n.language.startsWith('zh')
  const evidence = component.evidence ?? []
  return (
    <div className="bg-card flex flex-col gap-3 rounded-xl border p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="truncate text-sm font-semibold">{component.name}</span>
            {component.hot ? (
              <Badge variant="secondary" className="px-1.5 py-0 text-[10px]">
                {t('aiInfra.hot')}
              </Badge>
            ) : null}
          </div>
          <p className="mt-1 truncate text-[11px] text-muted-foreground">
            {[component.org, component.rel].filter(Boolean).join(' · ')}
          </p>
        </div>
        <Badge
          variant="outline"
          className={`shrink-0 gap-1 text-[10px] ${statusBadgeClass(component.status)}`}
        >
          <StatusIcon status={component.status} />
          {t(statusLabelKey(component.status))}
        </Badge>
      </div>

      <p className="text-xs leading-relaxed text-muted-foreground">
        {component.description}
      </p>
      {component.why ? (
        <p className="rounded-md bg-muted/50 px-2.5 py-2 text-[11px] leading-relaxed text-muted-foreground">
          <span className="font-medium text-foreground/80">
            {t('aiInfra.why')}
            {isZh ? '：' : ': '}
          </span>
          {component.why}
        </p>
      ) : null}

      {component.status === 'detected' ? (
        <div className="space-y-1">
          <div className="flex items-center gap-1.5">
            <span className="text-[11px] font-medium text-muted-foreground">
              {t('aiInfra.evidence')}
            </span>
            {component.health === 'healthy' ? (
              <Badge variant="secondary" className="px-1.5 py-0 text-[10px] text-emerald-600">
                {t('aiInfra.health.healthy')}
              </Badge>
            ) : component.health === 'degraded' ? (
              <Badge variant="secondary" className="px-1.5 py-0 text-[10px] text-amber-600">
                {t('aiInfra.health.degraded')}
              </Badge>
            ) : null}
          </div>
          <ul className="space-y-0.5">
            {evidence.slice(0, 3).map((item, index) => (
              <li
                key={`${item.kind}-${item.name}-${index}`}
                className="truncate font-mono text-[10px] text-muted-foreground"
                title={[item.kind, item.namespace, item.name, item.detail]
                  .filter(Boolean)
                  .join(' ')}
              >
                {item.kind}
                {item.namespace ? ` ${item.namespace}/` : ' '}
                {item.name}
                {item.detail ? ` · ${item.detail}` : ''}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {component.status === 'not_found' ? (
        <p className="text-[11px] text-muted-foreground">
          {t('aiInfra.notFoundHint')}
        </p>
      ) : null}

      {component.status === 'unknown' && component.detectionHint ? (
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          {component.detectionHint}
        </p>
      ) : null}

      <div className="mt-auto flex flex-wrap gap-x-3 gap-y-1 border-t pt-2">
        <ExternalLink href={topicUrl}>{t('aiInfra.links.topic')}</ExternalLink>
        {component.link ? (
          <ExternalLink href={component.link}>
            {component.linkText || t('aiInfra.links.course')}
          </ExternalLink>
        ) : null}
        {component.doc ? (
          <ExternalLink href={component.doc}>
            {component.docText || t('aiInfra.links.doc')}
          </ExternalLink>
        ) : null}
      </div>
    </div>
  )
}

export function AIInfraPage() {
  const { t, i18n } = useTranslation()
  const isZh = i18n.language.startsWith('zh')
  usePageTitle(t('nav.aiInfra'))
  const { currentCluster } = useCluster()
  const [selectedLayer, setSelectedLayer] = useState('L1')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [onlyHot, setOnlyHot] = useState(false)
  const [query, setQuery] = useState('')

  const stackQuery = useQuery({
    queryKey: ['ai-infra', 'stack', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<StackReport>('/ai-infra/stack', { signal }),
    enabled: !!currentCluster,
    refetchInterval: 60000,
  })

  const report = stackQuery.data
  const layers = report?.layers ?? []
  const summary = report?.summary

  const visibleLayers = useMemo(() => {
    const q = query.trim().toLowerCase()
    const matches = (c: ComponentStatus) => {
      if (statusFilter !== 'all' && c.status !== statusFilter) return false
      if (onlyHot && !c.hot) return false
      if (!q) return true
      return [c.name, c.id, c.org, c.description]
        .filter(Boolean)
        .some((value) => value.toLowerCase().includes(q))
    }
    const selected = layers.filter(
      (layer) => selectedLayer === 'all' || layer.id === selectedLayer
    )
    return selected
      .map((layer) => ({
        ...layer,
        components: layer.components.filter(matches),
      }))
      .filter((layer) => layer.components.length > 0)
  }, [layers, selectedLayer, statusFilter, onlyHot, query])

  const refresh = () => {
    stackQuery.refetch()
  }

  const errorMessage =
    stackQuery.error instanceof Error
      ? stackQuery.error.message
      : t('aiInfra.loadFailed')

  return (
    <div className="flex flex-col gap-4">
      <div className="relative overflow-hidden rounded-xl border bg-gradient-to-br from-sky-500/10 via-background to-emerald-500/10 p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="max-w-3xl">
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <Badge variant="secondary" className="text-[10px] uppercase tracking-wide">
                {t('aiInfra.badge')}
              </Badge>
              <span className="flex items-center gap-1 text-[11px] text-muted-foreground">
                <IconMap className="h-3.5 w-3.5" />
                {t('aiInfra.catalogVersion', { version: report?.catalogVersion ?? '—' })}
              </span>
            </div>
            <div className="flex items-center gap-2">
              <IconSparkles className="h-5 w-5 text-primary" />
              <h1 className="text-xl font-semibold">{t('aiInfra.title')}</h1>
            </div>
            <p className="mt-2 text-sm leading-relaxed text-muted-foreground">
              {t('aiInfra.description')}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {report?.atlasUrl ? (
              <Button variant="default" size="sm" asChild>
                <a href={report.atlasUrl} target="_blank" rel="noopener noreferrer">
                  {t('aiInfra.openAtlas')}
                  <IconExternalLink className="h-4 w-4" />
                </a>
              </Button>
            ) : null}
            <Button variant="outline" size="sm" onClick={refresh}>
              <IconRefresh className="h-4 w-4" />
              {t('common.actions.refresh')}
            </Button>
          </div>
        </div>
        {report?.partial ? (
          <div className="mt-4 flex gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-400">
            <IconAlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              <p className="font-medium">{t('aiInfra.partial')}</p>
              {(report.notes ?? []).length > 0 ? (
                <p className="mt-0.5 opacity-80">{report.notes?.join('；')}</p>
              ) : null}
            </div>
          </div>
        ) : null}
      </div>

      {stackQuery.isError ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-2 px-4 py-10 text-center">
            <IconAlertTriangle className="h-7 w-7 text-amber-500" />
            <p className="text-sm font-medium">{t('aiInfra.loadFailed')}</p>
            <p className="max-w-lg text-xs text-muted-foreground">{errorMessage}</p>
            <Button variant="outline" size="sm" onClick={refresh}>
              <IconRefresh className="h-4 w-4" />
              {t('common.actions.refresh')}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">{t('aiInfra.summary.detected')}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {stackQuery.isLoading ? '—' : `${summary?.detected ?? 0}/${summary?.total ?? 0}`}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('aiInfra.summary.unknownCount', { count: summary?.unknown ?? 0 })}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">{t('aiInfra.summary.hot')}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {stackQuery.isLoading
                ? '—'
                : `${summary?.hotDetected ?? 0}/${summary?.hotTotal ?? 0}`}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('aiInfra.summary.hotHint')}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">{t('aiInfra.summary.layers')}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">
              {stackQuery.isLoading ? '—' : `${summary?.layersCovered ?? 0}/7`}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('aiInfra.summary.layersHint', {
                nodes: summary?.nodes ?? 0,
                workloads: summary?.workloads ?? 0,
              })}
            </p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="px-4 py-4">
            <p className="text-xs text-muted-foreground">{t('aiInfra.summary.gpu')}</p>
            <p className="mt-1 flex items-baseline gap-1 text-2xl font-semibold tabular-nums">
              {stackQuery.isLoading ? '—' : (summary?.gpuResources ?? 0)}
              <span className="text-xs font-normal text-muted-foreground">
                {t('aiInfra.summary.gpuUnit')}
              </span>
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t('aiInfra.summary.gpuHint', { nodes: summary?.gpuNodes ?? 0 })}
            </p>
          </CardContent>
        </Card>
      </div>

      {report && report.recommendations.length > 0 ? (
        <Card>
          <CardHeader className="pb-3">
            <div className="flex items-center gap-2">
              <IconSparkles className="h-4 w-4 text-primary" />
              <CardTitle className="text-sm">{t('aiInfra.recommendations.title')}</CardTitle>
            </div>
            <p className="text-xs text-muted-foreground">
              {t('aiInfra.recommendations.description')}
            </p>
          </CardHeader>
          <CardContent>
            <div className="grid gap-2 md:grid-cols-2">
              {report.recommendations.slice(0, 6).map((item) => (
                <div
                  key={item.layer}
                  className="flex items-start justify-between gap-3 rounded-lg border px-3 py-2.5"
                >
                  <div className="min-w-0">
                    <p className="text-xs font-medium">
                      {t('aiInfra.recommendations.layerGap', {
                        layer: item.layer,
                        name: t(`aiInfra.layerNames.${item.layer}`),
                        count: item.missing?.length ?? item.componentIds.length,
                      })}
                    </p>
                    <p className="mt-1 line-clamp-2 text-[11px] text-muted-foreground">
                      {t('aiInfra.recommendations.detail', {
                        names: (item.missing ?? []).join(isZh ? '、' : ', '),
                      })}
                    </p>
                  </div>
                  <ExternalLink href={item.topicUrl}>
                    {t('aiInfra.recommendations.read')}
                  </ExternalLink>
                </div>
              ))}
            </div>
          </CardContent>
        </Card>
      ) : null}

      {!stackQuery.isLoading && !stackQuery.isError ? (
        <>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-8">
            <button
              type="button"
              onClick={() => setSelectedLayer('all')}
              className={`flex flex-col gap-1 rounded-xl border p-3 text-left transition-colors hover:bg-accent ${
                selectedLayer === 'all' ? 'border-primary bg-primary/5' : 'bg-card'
              }`}
            >
              <span className="text-sm font-semibold">{t('aiInfra.layers.all')}</span>
              <span className="text-[11px] text-muted-foreground">
                {t('aiInfra.layers.allCount', {
                  detected: summary?.detected ?? 0,
                  total: summary?.total ?? 0,
                })}
              </span>
            </button>
            {layers.map((layer) => (
              <button
                key={layer.id}
                type="button"
                onClick={() => setSelectedLayer(layer.id)}
                className={`flex flex-col gap-1 rounded-xl border p-3 text-left transition-colors hover:bg-accent ${
                  selectedLayer === layer.id ? 'border-primary bg-primary/5' : 'bg-card'
                }`}
              >
                <span className="flex items-center justify-between gap-1">
                  <span className="text-[11px] font-mono text-muted-foreground">{layer.id}</span>
                  <span className="text-[11px] tabular-nums text-muted-foreground">
                    {layer.detected}/{layer.total}
                  </span>
                </span>
                <span className="text-sm font-semibold leading-tight">{layer.name}</span>
                <div className="mt-1 h-1 w-full overflow-hidden rounded-full bg-muted">
                  <div
                    className="h-full rounded-full bg-primary"
                    style={{ width: `${layer.total ? Math.round((layer.detected / layer.total) * 100) : 0}%` }}
                  />
                </div>
                <span className="text-[10px] text-muted-foreground">
                  {t('aiInfra.layers.hot', {
                    detected: layer.hotDetected,
                    total: layer.hotTotal,
                  })}
                </span>
              </button>
            ))}
          </div>

          <Card>
            <CardContent className="flex flex-wrap items-center gap-2 p-3">
              <div className="relative min-w-[220px] flex-1">
                <IconSearch className="pointer-events-none absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                  placeholder={t('aiInfra.filters.search')}
                  className="pl-8"
                />
              </div>
              {(['all', 'detected', 'not_found', 'unknown'] as StatusFilter[]).map((value) => (
                <Button
                  key={value}
                  type="button"
                  size="sm"
                  variant={statusFilter === value ? 'default' : 'outline'}
                  onClick={() => setStatusFilter(value)}
                >
                  {value === 'all'
                    ? t('aiInfra.filters.all')
                    : t(statusLabelKey(value))}
                </Button>
              ))}
              <Button
                type="button"
                size="sm"
                variant={onlyHot ? 'default' : 'outline'}
                onClick={() => setOnlyHot((value) => !value)}
              >
                {t('aiInfra.hot')}
              </Button>
            </CardContent>
          </Card>

          {visibleLayers.length === 0 ? (
            <Card>
              <CardContent className="flex flex-col items-center gap-2 px-4 py-10 text-center">
                <IconCpu className="h-7 w-7 text-muted-foreground" />
                <p className="text-sm font-medium">{t('aiInfra.empty.title')}</p>
                <p className="max-w-md text-xs text-muted-foreground">
                  {t('aiInfra.empty.description')}
                </p>
              </CardContent>
            </Card>
          ) : (
            visibleLayers.map((layer) => (
              <section key={layer.id} className="space-y-3">
                <div className="flex flex-wrap items-end justify-between gap-3">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
                        {layer.id}
                      </span>
                      <h2 className="text-base font-semibold">{layer.name}</h2>
                      <Badge variant="outline" className="text-[10px]">
                        {t('aiInfra.layers.detectedCount', {
                          detected: layer.detected,
                          total: layer.total,
                        })}
                      </Badge>
                    </div>
                    <p className="mt-1 text-xs text-muted-foreground">{layer.description}</p>
                  </div>
                  <div className="flex flex-wrap items-center gap-3">
                    <ExternalLink href={layer.topicUrl}>{layer.topicLabel}</ExternalLink>
                    {layer.extraUrl ? (
                      <ExternalLink href={layer.extraUrl}>{layer.extraLabel}</ExternalLink>
                    ) : null}
                  </div>
                </div>
                <div className="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
                  {layer.components.map((component) => (
                    <ComponentCard
                      key={component.id}
                      component={component}
                      topicUrl={layer.topicUrl}
                    />
                  ))}
                </div>
              </section>
            ))
          )}
        </>
      ) : null}

      {stackQuery.isLoading ? (
        <div className="grid gap-3 lg:grid-cols-2 2xl:grid-cols-3">
          {Array.from({ length: 6 }).map((_, index) => (
            <div key={index} className="bg-card h-40 animate-pulse rounded-xl border" />
          ))}
        </div>
      ) : null}
    </div>
  )
}