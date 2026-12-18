import { useAIChatContext } from '@/contexts/ai-chat-context'
import { IconFileText, IconRefresh, IconSparkles } from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { apiClient } from '@/lib/api-client'
import { formatDate } from '@/lib/utils'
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

interface HealthCheck {
  id: string
  category: string
  severity: string
  count: number
  sample?: string
}

interface HealthReport {
  score: number
  generatedAt: string
  prometheusEnabled: boolean
  checks: HealthCheck[]
  controlPlane: Array<{ name: string; ready: number; total: number }>
  topNodes: Array<{ node: string; cpuPercent: number; memPercent: number }>
  topPods: Array<{
    namespace: string
    pod: string
    cpuCores: number
    memBytes: number
  }>
}

const scoreTone = (score: number) =>
  score >= 90
    ? 'bg-emerald-500'
    : score >= 70
      ? 'bg-amber-500'
      : 'bg-destructive'

// Locale bundles catch up incrementally; fallbacks keep brand-new checks
// readable while health.checks.<id> translations are still missing.
const CHECK_TITLE_FALLBACKS: Record<string, string> = {
  pod_oom_killed: '{{count}} containers were killed by the OOM killer',
  service_no_endpoints: '{{count}} services have no ready endpoints',
  workload_degraded: '{{count}} workloads are below the desired replicas',
}

const CHECK_ADVICE_FALLBACKS: Record<string, string> = {
  pod_oom_killed:
    'Compare memory limits with actual usage; raise the limit or fix the memory leak, then restart the workload.',
  service_no_endpoints:
    'Verify the Service selector matches its pods and that the pods pass their readiness probes.',
  workload_degraded:
    'Check workload events, pod readiness and resource quotas for the affected replicas.',
}

const POD_SAMPLE_CHECK_IDS = new Set([
  'pod_crashloop',
  'pod_oom_killed',
  'pod_image_pull',
  'pod_stuck_pending',
])

// Deep link into the log center from a check sample. Pod checks carry
// "namespace/pod"; workload_degraded carries "kind/namespace/name" and
// services only warrant a namespace preselection.
function checkLogsHref(check: HealthCheck): string | null {
  if (!check.sample || check.category !== 'workloads') return null
  const parts = check.sample.split('/')
  const params = new URLSearchParams()
  if (parts.length === 2 && POD_SAMPLE_CHECK_IDS.has(check.id)) {
    params.set('namespace', parts[0])
    params.set('pod', parts[1])
  } else if (parts.length === 2 || parts.length === 3) {
    params.set('namespace', parts[parts.length === 3 ? 1 : 0])
  } else {
    return null
  }
  return `/logs?${params.toString()}`
}

function buildCheckPrompt(check: HealthCheck): string {
  const lines = [
    `Investigate Kubernetes health check "${check.id}" (severity: ${check.severity}, affected: ${check.count}).`,
  ]
  if (check.sample) {
    lines.push(`Sample resource: ${check.sample}`)
  }
  lines.push(
    'Please correlate related events and logs to find the root cause and suggest remediation steps.'
  )
  return lines.join('\n')
}

function percentBar(percent: number) {
  const clamped = Math.max(0, Math.min(100, percent))
  const tone =
    clamped >= 90
      ? 'bg-destructive'
      : clamped >= 70
        ? 'bg-amber-500'
        : 'bg-emerald-500'
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-24 overflow-hidden rounded-full bg-muted">
        <div
          className={`h-full rounded-full ${tone}`}
          style={{ width: `${clamped}%` }}
        />
      </div>
      <span className="text-xs text-muted-foreground">
        {percent.toFixed(1)}%
      </span>
    </div>
  )
}

export function HealthDiagnosticsPage() {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()
  const { openChatWithPrompt } = useAIChatContext()
  usePageTitle(t('nav.diagnostics'))

  const reportQuery = useQuery({
    queryKey: ['health-report', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<HealthReport>('/health-report', { signal }),
    enabled: !!currentCluster,
    refetchInterval: 60000,
  })
  const report = reportQuery.data

  const checksByCategory = (report?.checks ?? []).reduce<
    Record<string, HealthCheck[]>
  >((acc, check) => {
    ;(acc[check.category] ??= []).push(check)
    return acc
  }, {})

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-lg font-extrabold">{t('nav.diagnostics')}</h1>
          <p className="text-sm text-muted-foreground">
            {t('health.description')}
          </p>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={() => reportQuery.refetch()}
        >
          <IconRefresh className="h-4 w-4" />
          {t('common.actions.refresh')}
        </Button>
      </div>

      <Card>
        <CardContent className="flex flex-wrap items-center gap-6 px-4 py-4">
          <div className="flex items-center gap-4">
            <div
              className={`flex h-20 w-20 items-center justify-center rounded-full text-2xl font-bold text-white ${scoreTone(report?.score ?? 100)}`}
            >
              {report?.score ?? '-'}
            </div>
            <div>
              <p className="text-sm font-medium">{t('health.score')}</p>
              <p className="text-xs text-muted-foreground">
                {report ? formatDate(report.generatedAt) : ''}
              </p>
            </div>
          </div>
          <div className="text-sm text-muted-foreground">
            {reportQuery.isLoading
              ? t('common.messages.loading')
              : (report?.checks ?? []).length === 0
                ? t('health.allHealthy')
                : t('health.issuesFound', {
                    count: (report?.checks ?? []).length,
                  })}
          </div>
        </CardContent>
      </Card>

      {(report?.checks ?? []).length > 0 ? (
        <div className="grid gap-3 md:grid-cols-2">
          {Object.entries(checksByCategory).map(([category, checks]) => (
            <Card key={category}>
              <CardHeader className="pb-2">
                <CardTitle className="text-sm">
                  {t(`health.categories.${category}`)}
                </CardTitle>
              </CardHeader>
              <CardContent className="space-y-2">
                {checks.map((check) => {
                  const advice = CHECK_ADVICE_FALLBACKS[check.id]
                  const logsHref = checkLogsHref(check)
                  return (
                    <div key={check.id} className="flex items-start gap-2">
                      <Badge
                        variant={
                          check.severity === 'critical'
                            ? 'destructive'
                            : 'secondary'
                        }
                      >
                        {t(`health.severities.${check.severity}`)}
                      </Badge>
                      <div className="min-w-0 flex-1 text-sm">
                        <p>
                          {t(`health.checks.${check.id}`, {
                            count: check.count,
                            defaultValue:
                              CHECK_TITLE_FALLBACKS[check.id] ?? check.id,
                          })}
                        </p>
                        {check.sample ? (
                          <p className="truncate font-mono text-xs text-muted-foreground">
                            {check.sample}
                          </p>
                        ) : null}
                        {advice ? (
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            {t(`health.checks.${check.id}.advice`, {
                              defaultValue: advice,
                            })}
                          </p>
                        ) : null}
                        <div className="mt-1.5 flex flex-wrap gap-1.5">
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-6 px-2 text-[11px]"
                            onClick={() =>
                              openChatWithPrompt(buildCheckPrompt(check), {
                                autoSend: true,
                              })
                            }
                          >
                            <IconSparkles className="mr-1 size-3" />
                            {t('health.askAI', 'Ask AI')}
                          </Button>
                          {logsHref ? (
                            <Button
                              asChild
                              variant="outline"
                              size="sm"
                              className="h-6 px-2 text-[11px]"
                            >
                              <Link to={logsHref}>
                                <IconFileText className="mr-1 size-3" />
                                {t('health.viewLogs', 'View Logs')}
                              </Link>
                            </Button>
                          ) : null}
                        </div>
                      </div>
                    </div>
                  )
                })}
              </CardContent>
            </Card>
          ))}
        </div>
      ) : null}

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm">{t('health.controlPlane')}</CardTitle>
        </CardHeader>
        <CardContent>
          {(report?.controlPlane ?? []).length === 0 ? (
            <p className="py-2 text-sm text-muted-foreground">
              {t('health.controlPlaneEmpty')}
            </p>
          ) : (
            <div className="flex flex-wrap gap-3">
              {(report?.controlPlane ?? []).map((component) => (
                <div
                  key={component.name}
                  className="rounded-md border px-3 py-2 text-sm"
                >
                  <p className="font-mono text-xs">{component.name}</p>
                  <p
                    className={`font-medium ${component.ready < component.total ? 'text-amber-500' : 'text-emerald-500'}`}
                  >
                    {t('health.readyCount', {
                      ready: component.ready,
                      total: component.total,
                    })}
                  </p>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <div className="grid gap-3 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">
              {t('health.topNodes.title')}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {!report?.prometheusEnabled ? (
              <p className="py-2 text-sm text-muted-foreground">
                {t('health.prometheusRequired')}
              </p>
            ) : (report?.topNodes ?? []).length === 0 ? (
              <p className="py-2 text-sm text-muted-foreground">
                {t('health.noData')}
              </p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('common.fields.name')}</TableHead>
                    <TableHead>CPU</TableHead>
                    <TableHead>{t('health.topNodes.memory')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(report?.topNodes ?? []).map((node) => (
                    <TableRow key={node.node}>
                      <TableCell className="font-mono text-xs">
                        {node.node}
                      </TableCell>
                      <TableCell>
                        {Number.isNaN(node.cpuPercent)
                          ? '-'
                          : percentBar(node.cpuPercent)}
                      </TableCell>
                      <TableCell>
                        {Number.isNaN(node.memPercent)
                          ? '-'
                          : percentBar(node.memPercent)}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">
              {t('health.topPods.title')}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {!report?.prometheusEnabled ? (
              <p className="py-2 text-sm text-muted-foreground">
                {t('health.prometheusRequired')}
              </p>
            ) : (report?.topPods ?? []).length === 0 ? (
              <p className="py-2 text-sm text-muted-foreground">
                {t('health.noData')}
              </p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('common.fields.name')}</TableHead>
                    <TableHead>CPU</TableHead>
                    <TableHead>{t('health.topPods.memory')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(report?.topPods ?? []).map((pod) => (
                    <TableRow key={`${pod.namespace}/${pod.pod}`}>
                      <TableCell className="font-mono text-xs">
                        {pod.namespace}/{pod.pod}
                      </TableCell>
                      <TableCell>{pod.cpuCores.toFixed(3)} cores</TableCell>
                      <TableCell>
                        {(pod.memBytes / 1024 / 1024).toFixed(1)} MiB
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
