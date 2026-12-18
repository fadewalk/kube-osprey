import { useMemo } from 'react'
import { useAIChatContext } from '@/contexts/ai-chat-context'
import { useAuth } from '@/contexts/auth-context'
import {
  IconBell,
  IconChartLine,
  IconClipboardCheck,
  IconCpu,
  IconFileText,
  IconGauge,
  IconLayoutDashboard,
  IconRobot,
  IconServer2,
  IconSparkles,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { apiClient } from '@/lib/api-client'
import { fetchAlerts } from '@/lib/api/alertmanager'
import { usePendingChangePlanCount } from '@/lib/api/changeplans'
import { fetchGPUFinOps, formatFinOpsMoney } from '@/lib/api/gpu'
import { useCluster } from '@/hooks/use-cluster'
import { usePageTitle } from '@/hooks/use-page-title'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

interface Overview {
  nodes: number
  healthyNodes: number
  quarantinedNodes: number
  capacity: number
  allocated: number
  free: number
  pendingGpuJobs: number
}

const utilizationTone = (ratio: number) =>
  ratio >= 0.9
    ? 'bg-destructive'
    : ratio >= 0.7
      ? 'bg-amber-500'
      : 'bg-emerald-500'

interface HealthReportLite {
  score: number
  checks: Array<{
    id: string
    category: string
    severity: string
    count: number
    sample?: string
  }>
}

const severityRank: Record<string, number> = {
  critical: 0,
  warning: 1,
  info: 2,
}

// Locale bundles catch up incrementally; fallbacks keep brand-new checks
// readable while health.checks.<id> translations are still missing.
const CHECK_TITLE_FALLBACKS: Record<string, string> = {
  pod_oom_killed: '{{count}} containers were OOM-killed',
  service_no_endpoints: '{{count}} services have no ready endpoints',
  workload_degraded: '{{count}} workloads are below the desired replicas',
}

const scoreToneClass = (score: number) =>
  score >= 90
    ? 'bg-emerald-500'
    : score >= 70
      ? 'bg-amber-500'
      : 'bg-destructive'

function alertDisplayName(alert: {
  labels?: Record<string, string>
  annotations?: Record<string, string>
  fingerprint?: string
}): string {
  return (
    alert.labels?.alertname ||
    alert.annotations?.summary ||
    alert.annotations?.message ||
    alert.fingerprint ||
    ''
  )
}

function ClusterHealthCard() {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()

  const healthQuery = useQuery({
    queryKey: ['health-report', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<HealthReportLite>('/health-report', { signal }),
    enabled: !!currentCluster,
    refetchInterval: 60000,
  })
  // AlertManager is optional: 4xx/503 must degrade silently, so the alerts
  // block simply stays hidden instead of surfacing an error state.
  const alertsQuery = useQuery({
    queryKey: ['alertmanager-alerts', currentCluster],
    queryFn: ({ signal }) => fetchAlerts(signal),
    enabled: !!currentCluster,
    refetchInterval: 30000,
    retry: false,
  })

  const report = healthQuery.data
  const loading = healthQuery.isLoading
  const abnormalChecks = useMemo(
    () =>
      (report?.checks ?? []).filter(
        (check) => check.severity === 'critical' || check.severity === 'warning'
      ),
    [report]
  )
  const keyChecks = useMemo(
    () =>
      [...abnormalChecks]
        .sort(
          (a, b) =>
            (severityRank[a.severity] ?? 9) - (severityRank[b.severity] ?? 9) ||
            b.count - a.count
        )
        .slice(0, 3),
    [abnormalChecks]
  )
  const firingAlerts = useMemo(
    () =>
      (alertsQuery.data ?? []).filter(
        (alert) =>
          alert.status?.state === 'active' &&
          (alert.status.silencedBy?.length ?? 0) === 0
      ),
    [alertsQuery.data]
  )
  const topAlerts = firingAlerts.slice(0, 2)

  return (
    <Card className="flex flex-col">
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconGauge className="size-4 text-muted-foreground" />
          {t('aiSreHome.clusterHealth.title', 'Cluster Health & Alerts')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t(
            'aiSreHome.clusterHealth.description',
            'Health score, key risks and firing alerts'
          )}
        </p>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-4">
        <div className="flex items-center gap-4">
          <div
            className={`flex h-16 w-16 shrink-0 items-center justify-center rounded-xl text-xl font-bold text-white ${
              report
                ? scoreToneClass(report.score)
                : 'bg-muted text-muted-foreground'
            }`}
          >
            {loading || healthQuery.isError ? '—' : report?.score}
          </div>
          <div className="grid flex-1 grid-cols-2 gap-3">
            <div>
              <p className="text-xs text-muted-foreground">
                {t('aiSreHome.clusterHealth.abnormalChecks', 'Abnormal checks')}
              </p>
              <p
                className={`mt-1 text-xl font-semibold tabular-nums ${
                  abnormalChecks.length > 0
                    ? 'text-amber-600 dark:text-amber-400'
                    : ''
                }`}
              >
                {loading ? '—' : abnormalChecks.length}
              </p>
            </div>
            <div>
              <p className="text-xs text-muted-foreground">
                {t('aiSreHome.clusterHealth.firingAlerts', 'Firing alerts')}
              </p>
              <p
                className={`mt-1 text-xl font-semibold tabular-nums ${
                  firingAlerts.length > 0 ? 'text-destructive' : ''
                }`}
              >
                {alertsQuery.isLoading ? '—' : firingAlerts.length}
              </p>
            </div>
          </div>
        </div>

        {healthQuery.isError ? (
          <p className="text-xs text-muted-foreground">
            {t(
              'aiSreHome.clusterHealth.unavailable',
              'Health report is unavailable right now.'
            )}
          </p>
        ) : loading ? (
          <p className="text-xs text-muted-foreground">
            {t('common.messages.loading')}
          </p>
        ) : keyChecks.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t(
              'aiSreHome.clusterHealth.allHealthy',
              'No abnormal checks detected.'
            )}
          </p>
        ) : (
          <div className="space-y-2">
            {keyChecks.map((check) => (
              <div key={check.id} className="flex items-start gap-2">
                <span
                  className={`mt-1.5 size-1.5 shrink-0 rounded-full ${
                    check.severity === 'critical'
                      ? 'bg-destructive'
                      : 'bg-amber-500'
                  }`}
                />
                <div className="min-w-0">
                  <p className="text-xs">
                    {t(`health.checks.${check.id}`, {
                      count: check.count,
                      defaultValue: CHECK_TITLE_FALLBACKS[check.id] ?? check.id,
                    })}
                  </p>
                  {check.sample ? (
                    <p className="truncate font-mono text-[10px] text-muted-foreground">
                      {check.sample}
                    </p>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        )}

        {alertsQuery.isSuccess ? (
          <div className="rounded-md border px-3 py-2">
            <p className="text-xs font-medium text-muted-foreground">
              {t('aiSreHome.clusterHealth.topAlerts', 'Top firing alerts')}
            </p>
            {topAlerts.length === 0 ? (
              <p className="mt-1 text-xs text-muted-foreground">
                {t('aiSreHome.clusterHealth.noFiring', 'No firing alerts.')}
              </p>
            ) : (
              <div className="mt-1 flex flex-col gap-1">
                {topAlerts.map((alert, index) => (
                  <p
                    key={alert.fingerprint ?? index}
                    className="truncate font-mono text-[11px]"
                    title={alertDisplayName(alert)}
                  >
                    {alertDisplayName(alert)}
                  </p>
                ))}
              </div>
            )}
          </div>
        ) : null}

        <div className="mt-auto flex flex-wrap items-center gap-2">
          <Button asChild size="sm" variant="outline">
            <Link to="/diagnostics">
              {t('aiSreHome.clusterHealth.openDiagnostics', 'Open Diagnostics')}
            </Link>
          </Button>
          <Button asChild size="sm" variant="ghost">
            <Link to="/alerts">
              {t('aiSreHome.clusterHealth.openAlerts', 'Alert Center')}
            </Link>
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function GpuHealthCard() {
  const { t } = useTranslation()
  const { capabilities } = useAuth()
  const { currentCluster } = useCluster()

  const overviewQuery = useQuery({
    queryKey: ['gpu', 'overview', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<Overview>('/gpu/overview', { signal }),
    enabled: !!currentCluster,
    refetchInterval: 30000,
  })
  // FinOps summary with the backend defaults (1h window, 15% SM threshold);
  // static allocation degrades gracefully when DCGM is absent. Skipped on
  // GPU-less clusters so no useless request or all-zero banner shows up.
  const finopsQuery = useQuery({
    queryKey: ['gpu', 'finops-summary', currentCluster],
    queryFn: ({ signal }) =>
      fetchGPUFinOps(
        currentCluster ?? '',
        undefined,
        undefined,
        undefined,
        undefined,
        signal
      ),
    enabled: !!currentCluster && (overviewQuery.data?.capacity ?? 0) > 0,
    refetchInterval: 60000,
    retry: false,
  })

  const overview = overviewQuery.data
  const loading = overviewQuery.isLoading
  const usage =
    overview && overview.capacity > 0
      ? overview.allocated / overview.capacity
      : 0
  const finops = finopsQuery.data
  const wasteCount =
    finops && finops.dcgmAvailable
      ? finops.summary.idleCandidateGpus +
        finops.summary.zombieAllocGpus +
        finops.summary.skewPods
      : 0
  // Money estimate hidden when cost display is off globally or in the report.
  const showCost =
    (capabilities?.finopsCostDisplayEnabled ?? true) &&
    (finops?.costEnabled ?? true)

  // Non-GPU clusters get a compact friendly empty state instead of all-zero
  // progress bars and FinOps waste hints.
  if (!loading && (overview?.capacity ?? 0) === 0) {
    return (
      <Card className="flex flex-col">
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-sm">
            <IconCpu className="size-4 text-muted-foreground" />
            {t('aiSreHome.gpu.title')}
          </CardTitle>
          <p className="text-xs text-muted-foreground">
            {t('aiSreHome.gpu.description')}
          </p>
        </CardHeader>
        <CardContent className="flex flex-1 flex-col gap-3">
          <div className="flex items-center gap-3 rounded-md border border-dashed px-3 py-3">
            <IconCpu className="size-5 shrink-0 text-muted-foreground" />
            <div className="min-w-0">
              <p className="text-sm font-medium">
                {t('aiSreHome.gpu.noGpu.title', 'No GPU nodes detected')}
              </p>
              <p className="mt-0.5 text-xs text-muted-foreground">
                {t(
                  'aiSreHome.gpu.noGpu.description',
                  'GPU monitoring and FinOps will show up here once GPU nodes join the cluster.'
                )}
              </p>
            </div>
          </div>
          <Button asChild size="sm" variant="outline" className="mt-auto w-fit">
            <Link to="/gpu">{t('aiSreHome.gpu.openMonitor')}</Link>
          </Button>
        </CardContent>
      </Card>
    )
  }

  return (
    <Card className="flex flex-col">
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconCpu className="size-4 text-muted-foreground" />
          {t('aiSreHome.gpu.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('aiSreHome.gpu.description')}
        </p>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-4">
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div>
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.capacity')}
            </p>
            <p className="mt-1 text-xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.capacity ?? 0)}
            </p>
          </div>
          <div>
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.allocated')}
            </p>
            <p className="mt-1 text-xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.allocated ?? 0)}
            </p>
          </div>
          <div>
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.free')}
            </p>
            <p className="mt-1 text-xl font-semibold tabular-nums">
              {loading ? '—' : (overview?.free ?? 0)}
            </p>
          </div>
          <div>
            <p className="text-xs text-muted-foreground">
              {t('gpu.summary.pending')}
            </p>
            <p
              className={`mt-1 text-xl font-semibold tabular-nums ${
                (overview?.pendingGpuJobs ?? 0) > 0 ? 'text-amber-500' : ''
              }`}
            >
              {loading ? '—' : (overview?.pendingGpuJobs ?? 0)}
            </p>
          </div>
        </div>

        <div>
          <div className="mb-2 flex items-baseline justify-between text-xs text-muted-foreground">
            <span>{t('aiSreHome.gpu.utilization')}</span>
            <span className="font-mono tabular-nums">
              {loading
                ? '—'
                : `${Math.round(usage * 100)}% · ${t('gpu.summary.nodes', {
                    count: overview?.nodes ?? 0,
                    healthy: overview?.healthyNodes ?? 0,
                  })}`}
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
            <div
              className={`h-full rounded-full ${utilizationTone(usage)}`}
              style={{ width: `${loading ? 0 : Math.round(usage * 100)}%` }}
            />
          </div>
        </div>

        {finopsQuery.isLoading && !finops ? (
          <p className="text-xs text-muted-foreground">
            {t('aiSreHome.gpu.finops.loading')}
          </p>
        ) : finops ? (
          <div
            className={`flex flex-wrap items-center gap-2 rounded-md border px-3 py-2 text-xs ${
              finops.dcgmAvailable && wasteCount > 0
                ? 'border-amber-500/50 bg-amber-500/5'
                : 'bg-muted/30'
            }`}
          >
            {finops.dcgmAvailable ? (
              <>
                <span
                  className={
                    wasteCount > 0 ? 'font-medium text-amber-600' : undefined
                  }
                >
                  {t('aiSreHome.gpu.finops.waste', {
                    idle: finops.summary.idleCandidateGpus,
                    zombie: finops.summary.zombieAllocGpus,
                    skew: finops.summary.skewPods,
                  })}
                </span>
                {showCost &&
                wasteCount > 0 &&
                finops.summary.estimatedWastedMonthlyCost > 0 ? (
                  <span className="text-amber-600 tabular-nums">
                    {t('aiSreHome.gpu.finops.wasteCost', {
                      amount: formatFinOpsMoney(
                        finops.summary.estimatedWastedMonthlyCost,
                        finops.summary.currency
                      ),
                    })}
                  </span>
                ) : null}
                {wasteCount > 0 ? (
                  <Button
                    asChild
                    size="sm"
                    variant="outline"
                    className="h-6 px-2 text-[11px]"
                  >
                    <Link to="/gpu">{t('aiSreHome.gpu.finops.review')}</Link>
                  </Button>
                ) : (
                  <span className="text-muted-foreground">
                    {t('aiSreHome.gpu.finops.clean')}
                  </span>
                )}
              </>
            ) : (
              <span className="flex flex-wrap items-center gap-2 text-muted-foreground">
                {t('aiSreHome.gpu.finops.dcgmOff', {
                  count: finops.summary.totalRequested,
                })}
                <Badge variant="outline" className="text-[10px]">
                  {t('aiSreHome.gpu.finops.noDcgm')}
                </Badge>
              </span>
            )}
          </div>
        ) : null}

        <div className="mt-auto flex flex-wrap items-center gap-2 text-xs">
          <Button asChild size="sm" variant="outline">
            <Link to="/gpu">{t('aiSreHome.gpu.openMonitor')}</Link>
          </Button>
          <Button asChild size="sm" variant="ghost">
            <Link to="/gpu-fleet">{t('nav.gpuFleet')}</Link>
          </Button>
          {loading
            ? null
            : (overview?.quarantinedNodes ?? 0) > 0 && (
                <Badge
                  variant="secondary"
                  className="border-amber-500/50 text-amber-600"
                >
                  {t('gpu.summary.quarantined', {
                    count: overview?.quarantinedNodes ?? 0,
                  })}
                </Badge>
              )}
        </div>
      </CardContent>
    </Card>
  )
}

function AssistantCard() {
  const { t } = useTranslation()
  const { openChat } = useAIChatContext()
  const { data: pendingCount } = usePendingChangePlanCount()

  return (
    <Card className="flex flex-col">
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center gap-2 text-sm">
          <IconRobot className="size-4 text-muted-foreground" />
          {t('aiSreHome.assistant.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('aiSreHome.assistant.description')}
        </p>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-4">
        <Button onClick={() => openChat()} className="w-fit">
          <IconSparkles className="size-4" />
          {t('aiSreHome.assistant.start')}
        </Button>

        <div className="mt-auto rounded-md border px-3 py-2">
          <div className="flex items-center justify-between gap-2">
            <span className="flex items-center gap-2 text-sm font-medium">
              <IconClipboardCheck className="size-4 text-muted-foreground" />
              {t('nav.changePlans')}
            </span>
            {pendingCount ? (
              <Badge
                variant="secondary"
                className="bg-amber-500/15 text-amber-600 dark:text-amber-400"
              >
                {t('changePlans.badge.pending', { count: pendingCount })}
              </Badge>
            ) : (
              <Badge variant="outline">{t('aiSreHome.approvals.clear')}</Badge>
            )}
          </div>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('aiSreHome.approvals.description')}
          </p>
          <Button asChild size="sm" variant="ghost" className="mt-1 px-2">
            <Link to="/change-plans">{t('aiSreHome.approvals.action')}</Link>
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

function BaseOverviewCard() {
  const { t } = useTranslation()

  return (
    <Link to="/cluster-overview" className="group block">
      <Card className="transition-colors group-hover:border-primary/40 group-hover:bg-accent/40">
        <CardContent className="flex items-center gap-3 px-4 py-4">
          <IconLayoutDashboard className="size-6 shrink-0 text-muted-foreground" />
          <div className="min-w-0">
            <p className="text-sm font-medium">{t('aiSreHome.base.title')}</p>
            <p className="mt-0.5 truncate text-xs text-muted-foreground">
              {t('aiSreHome.base.description')}
            </p>
          </div>
        </CardContent>
      </Card>
    </Link>
  )
}

function QuickLinkCard({
  to,
  icon: Icon,
  title,
  description,
}: {
  to: string
  icon: typeof IconCpu
  title: string
  description: string
}) {
  return (
    <Link to={to} className="group block">
      <Card className="h-full transition-colors group-hover:border-primary/40 group-hover:bg-accent/40">
        <CardContent className="px-4 py-3">
          <div className="flex items-center gap-2 text-sm font-medium">
            <Icon className="size-4 text-muted-foreground" />
            <span className="truncate">{title}</span>
          </div>
          <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">
            {description}
          </p>
        </CardContent>
      </Card>
    </Link>
  )
}

function QuickLinks() {
  const { t } = useTranslation()
  const links = [
    {
      to: '/gpu',
      icon: IconCpu,
      title: t('nav.gpu'),
      description: t('aiSreHome.quick.gpu'),
    },
    {
      to: '/gpu-fleet',
      icon: IconServer2,
      title: t('nav.gpuFleet'),
      description: t('aiSreHome.quick.gpuFleet'),
    },
    {
      to: '/diagnostics',
      icon: IconGauge,
      title: t('nav.diagnostics'),
      description: t('aiSreHome.quick.diagnostics'),
    },
    {
      to: '/logs',
      icon: IconFileText,
      title: t('nav.logCenter'),
      description: t('aiSreHome.quick.logs'),
    },
    {
      to: '/alerts',
      icon: IconBell,
      title: t('nav.alertCenter'),
      description: t('aiSreHome.quick.alerts'),
    },
    {
      to: '/prometheus',
      icon: IconChartLine,
      title: t('nav.prometheusExplorer'),
      description: t('aiSreHome.quick.prometheus'),
    },
  ]

  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
      {links.map((link) => (
        <QuickLinkCard key={link.to} {...link} />
      ))}
    </div>
  )
}

export function AiSreHome() {
  const { t } = useTranslation()
  usePageTitle(t('nav.aiSreHome'))

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-bold">{t('aiSreHome.title')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          {t('aiSreHome.description')}
        </p>
      </div>

      <div className="grid grid-cols-1 gap-4 @5xl/main:grid-cols-2">
        <ClusterHealthCard />
        <GpuHealthCard />
        <AssistantCard />
      </div>

      <QuickLinks />

      <BaseOverviewCard />
    </div>
  )
}
