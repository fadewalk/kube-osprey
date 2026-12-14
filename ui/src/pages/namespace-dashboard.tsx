import { useMemo } from 'react'
import {
  IconAlertTriangle,
  IconApps,
  IconArrowRight,
  IconNetwork,
  IconPackage,
  IconServer2,
  IconStack2,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router-dom'

import { ResourceType } from '@/types/api'
import { useResources } from '@/lib/api'
import { getAge } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

type NamespaceResource =
  | 'deployments'
  | 'statefulsets'
  | 'daemonsets'
  | 'jobs'
  | 'cronjobs'
  | 'pods'
  | 'services'
  | 'ingresses'
  | 'configmaps'
  | 'secrets'
  | 'persistentvolumeclaims'
  | 'events'

interface ResourceRow {
  resource: NamespaceResource
  titleKey: string
}

const categoryRows: {
  titleKey: string
  icon: typeof IconStack2
  rows: ResourceRow[]
}[] = [
  {
    titleKey: 'namespaceDashboard.workloads',
    icon: IconServer2,
    rows: [
      { resource: 'deployments', titleKey: 'nav.deployments' },
      { resource: 'statefulsets', titleKey: 'nav.statefulsets' },
      { resource: 'daemonsets', titleKey: 'nav.daemonsets' },
      { resource: 'jobs', titleKey: 'nav.jobs' },
      { resource: 'cronjobs', titleKey: 'nav.cronjobs' },
    ],
  },
  {
    titleKey: 'namespaceDashboard.network',
    icon: IconNetwork,
    rows: [
      { resource: 'services', titleKey: 'nav.services' },
      { resource: 'ingresses', titleKey: 'nav.ingresses' },
    ],
  },
  {
    titleKey: 'namespaceDashboard.config',
    icon: IconStack2,
    rows: [
      { resource: 'configmaps', titleKey: 'nav.configMaps' },
      { resource: 'secrets', titleKey: 'nav.secrets' },
    ],
  },
  {
    titleKey: 'namespaceDashboard.storage',
    icon: IconPackage,
    rows: [
      {
        resource: 'persistentvolumeclaims',
        titleKey: 'nav.persistentvolumeclaims',
      },
    ],
  },
]

function ResourceCountRow({
  resource,
  titleKey,
  namespace,
}: {
  resource: NamespaceResource
  titleKey: string
  namespace: string
}) {
  const { t } = useTranslation()
  // enabled keeps queries for types the user cannot access from flooding the
  // log with 403s; errors render as an unavailable count instead.
  const { data, error } = useResources(resource as ResourceType, namespace)

  const count = error ? null : (data?.length ?? 0)

  return (
    <Link
      to={`/${resource}?namespace=${encodeURIComponent(namespace)}`}
      className="hover:bg-accent/50 -mx-2 flex items-center justify-between rounded-md px-2 py-1.5 text-sm"
    >
      <span className="truncate">
        {t(titleKey, { defaultValue: titleKey })}
      </span>
      <span className="flex items-center gap-1">
        <span className="text-muted-foreground tabular-nums">
          {count ?? '-'}
        </span>
        <IconArrowRight className="text-muted-foreground/60 h-3.5 w-3.5" />
      </span>
    </Link>
  )
}

function PodsRow({ namespace }: { namespace: string }) {
  const { t } = useTranslation()
  const { data: pods } = useResources('pods', namespace)

  const summary = useMemo(() => {
    const items = pods || []
    const running = items.filter(
      (p) => p.status?.phase === 'Running' && !p.metadata?.deletionTimestamp
    ).length
    const pending = items.filter((p) => p.status?.phase === 'Pending').length
    const failed = items.filter(
      (p) =>
        p.status?.phase === 'Failed' ||
        p.metadata?.deletionTimestamp !== undefined
    ).length
    return { total: items.length, running, pending, failed }
  }, [pods])

  return (
    <Link
      to={`/pods?namespace=${encodeURIComponent(namespace)}`}
      className="hover:bg-accent/50 -mx-2 flex items-center justify-between rounded-md px-2 py-1.5 text-sm"
    >
      <span className="truncate">{t('nav.pods', 'Pods')}</span>
      <span className="flex items-center gap-1.5">
        {summary.failed > 0 && (
          <Badge variant="destructive" className="gap-1 px-1.5">
            <IconAlertTriangle className="h-3 w-3" />
            {summary.failed}
          </Badge>
        )}
        {summary.pending > 0 && (
          <Badge variant="outline" className="px-1.5">
            {t('status.pending', 'Pending')} {summary.pending}
          </Badge>
        )}
        <span className="text-muted-foreground tabular-nums">
          {summary.running}/{summary.total}
        </span>
        <IconArrowRight className="text-muted-foreground/60 h-3.5 w-3.5" />
      </span>
    </Link>
  )
}

interface AppGroup {
  name: string
  pods: number
  ready: number
  restarts: number
  images: string[]
  services: string[]
}

function podAppLabel(labels?: Record<string, string>) {
  if (!labels) return ''
  return (
    labels['app.kubernetes.io/name'] || labels.app || labels['k8s-app'] || ''
  )
}

function selectorMatches(
  selector: Record<string, string> | undefined,
  labels: Record<string, string> | undefined
) {
  if (!selector || !labels) return false
  const keys = Object.keys(selector)
  // An empty selector matches nothing on purpose: services without selectors
  // are backed by manually managed endpoints, not by these pods.
  if (keys.length === 0) return false
  return keys.every((key) => labels[key] === selector[key])
}

function AppLayersCard({ namespace }: { namespace: string }) {
  const { t } = useTranslation()
  const { data: pods } = useResources('pods', namespace)
  const { data: services } = useResources('services', namespace)

  const apps = useMemo(() => {
    const groups = new Map<string, AppGroup>()
    const unlabeled = t('namespaceDashboard.unlabeledApp', 'Unlabeled')

    for (const pod of pods || []) {
      const labels = pod.metadata?.labels as Record<string, string> | undefined
      const name = podAppLabel(labels) || unlabeled
      const group = groups.get(name) || {
        name,
        pods: 0,
        ready: 0,
        restarts: 0,
        images: [],
        services: [],
      }

      const statuses = pod.status?.containerStatuses || []
      const isReady =
        pod.status?.phase === 'Running' &&
        !pod.metadata?.deletionTimestamp &&
        statuses.every((container) => container.ready !== false)

      group.pods += 1
      if (isReady) group.ready += 1
      group.restarts += statuses.reduce(
        (sum, container) => sum + (container.restartCount || 0),
        0
      )

      for (const container of pod.spec?.containers || []) {
        if (container.image && !group.images.includes(container.image)) {
          group.images.push(container.image)
        }
      }

      for (const service of services || []) {
        const serviceName = service.metadata?.name
        if (
          serviceName &&
          !group.services.includes(serviceName) &&
          selectorMatches(
            service.spec?.selector as Record<string, string> | undefined,
            labels
          )
        ) {
          group.services.push(serviceName)
        }
      }

      groups.set(name, group)
    }

    return Array.from(groups.values()).sort((a, b) => {
      const aHealthy = a.pods > 0 && a.ready === a.pods ? 1 : 0
      const bHealthy = b.pods > 0 && b.ready === b.pods ? 1 : 0
      if (aHealthy !== bHealthy) return aHealthy - bHealthy
      return a.name.localeCompare(b.name)
    })
  }, [pods, services, t])

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2 pb-3">
        <div>
          <CardTitle className="flex items-center gap-2 text-base">
            <IconApps className="text-muted-foreground h-4 w-4" />
            {t('namespaceDashboard.applications', 'Applications')}
          </CardTitle>
          <p className="text-muted-foreground mt-1 text-sm">
            {t(
              'namespaceDashboard.applicationsHint',
              'Pods grouped by app.kubernetes.io/name / app / k8s-app, with replica health and linked services.'
            )}
          </p>
        </div>
        <Badge variant="outline" className="tabular-nums">
          {apps.length}
        </Badge>
      </CardHeader>
      <CardContent>
        {apps.length === 0 ? (
          <p className="text-muted-foreground py-4 text-center text-sm">
            {t(
              'namespaceDashboard.noApplications',
              'No pods in this namespace yet.'
            )}
          </p>
        ) : (
          <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
            {apps.map((app) => {
              const healthy = app.ready === app.pods
              return (
                <div
                  key={app.name}
                  className="bg-card rounded-lg border p-3 text-sm"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span
                        aria-hidden
                        className={`size-2 shrink-0 rounded-full ${
                          healthy ? 'bg-emerald-500' : 'bg-amber-500'
                        }`}
                      />
                      <span className="truncate font-medium">{app.name}</span>
                    </div>
                    <span
                      className={`shrink-0 font-mono text-xs tabular-nums ${
                        healthy ? 'text-muted-foreground' : 'text-amber-600'
                      }`}
                    >
                      {app.ready}/{app.pods}
                    </span>
                  </div>

                  <p className="text-muted-foreground mt-1.5 truncate font-mono text-xs">
                    {app.images.join(', ') || '-'}
                  </p>

                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    {app.services.map((service) => (
                      <Badge
                        key={service}
                        variant="secondary"
                        className="max-w-full truncate text-xs"
                      >
                        {service}
                      </Badge>
                    ))}
                    {app.restarts > 0 && (
                      <span className="text-xs text-amber-600 tabular-nums">
                        {t('namespaceDashboard.restarts', {
                          count: app.restarts,
                          defaultValue: '{{count}} restarts',
                        })}
                      </span>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function RecentEventsCard({ namespace }: { namespace: string }) {
  const { t } = useTranslation()
  const { data: events } = useResources('events', namespace)

  const recent = useMemo(() => {
    return (events || [])
      .slice()
      .sort(
        (a, b) =>
          new Date(
            b.lastTimestamp || b.eventTime || b.metadata?.creationTimestamp || 0
          ).getTime() -
          new Date(
            a.lastTimestamp || a.eventTime || a.metadata?.creationTimestamp || 0
          ).getTime()
      )
      .slice(0, 8)
  }, [events])

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-base">
          {t('namespaceDashboard.recentEvents', 'Recent Events')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {(recent || []).length === 0 ? (
          <p className="text-muted-foreground py-4 text-center text-sm">
            {t(
              'namespaceDashboard.noEvents',
              'No recent events in this namespace.'
            )}
          </p>
        ) : (
          recent.map((event) => (
            <div
              key={event.metadata?.uid}
              className="flex items-start justify-between gap-3 border-b pb-2 text-sm last:border-b-0 last:pb-0"
            >
              <div className="flex min-w-0 flex-col gap-0.5">
                <div className="flex items-center gap-2">
                  {event.type === 'Warning' && (
                    <IconAlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-500" />
                  )}
                  <span className="font-medium">
                    {event.involvedObject?.name}
                  </span>
                  <span className="text-muted-foreground truncate text-xs">
                    {event.reason}
                  </span>
                </div>
                <span className="text-muted-foreground line-clamp-2 text-xs">
                  {event.message}
                </span>
              </div>
              <span className="text-muted-foreground shrink-0 text-xs">
                {event.count && event.count > 1 ? `×${event.count}` : ''}
              </span>
            </div>
          ))
        )}
        <Link
          to={`/events?namespace=${encodeURIComponent(namespace)}`}
          className="app-link inline-flex items-center gap-1 text-sm"
        >
          {t('namespaceDashboard.viewAllEvents', 'View all events')}
          <IconArrowRight className="h-3.5 w-3.5" />
        </Link>
      </CardContent>
    </Card>
  )
}

export function NamespaceDashboard() {
  const { name = '' } = useParams()
  const { t } = useTranslation()
  const { data: namespaces } = useResources('namespaces')
  const namespace = (namespaces || []).find((ns) => ns.metadata?.name === name)

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{name}</h1>
          <p className="text-muted-foreground mt-1 flex items-center gap-3 text-sm">
            {namespace?.status?.phase && (
              <Badge variant="outline">{namespace.status.phase}</Badge>
            )}
            {namespace?.metadata?.creationTimestamp && (
              <span>
                {t('common.messages.timeAgo', {
                  time: getAge(namespace.metadata.creationTimestamp),
                })}
              </span>
            )}
          </p>
        </div>
      </div>

      <AppLayersCard namespace={name} />

      <div className="grid gap-4 lg:grid-cols-2">
        {categoryRows.map((category) => (
          <Card key={category.titleKey}>
            <CardHeader className="flex flex-row items-center gap-2 pb-2">
              <category.icon className="text-muted-foreground h-4 w-4" />
              <CardTitle className="text-base">
                {t(category.titleKey)}
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-0.5">
              {category.rows.map((row) => (
                <ResourceCountRow
                  key={row.resource}
                  resource={row.resource}
                  titleKey={row.titleKey}
                  namespace={name}
                />
              ))}
              {category.titleKey === 'namespaceDashboard.workloads' && (
                <PodsRow namespace={name} />
              )}
            </CardContent>
          </Card>
        ))}
      </div>

      <RecentEventsCard namespace={name} />
    </div>
  )
}

export default NamespaceDashboard
