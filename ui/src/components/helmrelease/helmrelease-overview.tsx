import { useMemo } from 'react'
import type { Pod } from 'kubernetes-types/core/v1'
import { useTranslation } from 'react-i18next'

import type { HelmRelease } from '@/types/api'
import { useArtifactHubCharts, useHelmCharts } from '@/lib/api'
import { formatDate, getAge, isVersionAtLeast } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  CompactRelatedResourcesCard,
  MetadataListCard,
} from '@/components/pod-overview-sidebar'
import { PodStatusIcon } from '@/components/pod-status-icon'
import { WorkloadSummaryCard } from '@/components/workload-overview-parts'
import { WorkloadPodsCard } from '@/components/workload-pods-card'

import {
  helmStatusToPodStatus,
  sortHelmRelatedResources,
  toHelmRelatedResource,
} from './helmrelease-utils'

export function HelmReleaseOverview({
  release,
  pods,
  isPodsLoading,
}: {
  release: HelmRelease
  pods?: Pod[]
  isPodsLoading: boolean
}) {
  const { t } = useTranslation()
  const annotations = release.metadata?.annotations || {}
  const relatedResources = useMemo(
    () =>
      sortHelmRelatedResources(
        (release.status?.resources || []).map(toHelmRelatedResource)
      ),
    [release.status?.resources]
  )

  return (
    <div className="@container/helmrelease-overview space-y-3">
      <HelmReleaseSummaryGrid release={release} />

      <div className="grid gap-3 @4xl/helmrelease-overview:grid-cols-3">
        <div className="space-y-3 @4xl/helmrelease-overview:col-span-2">
          <WorkloadPodsCard
            title={t('common.fields.pods')}
            pods={pods || []}
            isLoading={isPodsLoading}
            loadingText={t('common.messages.loadingPods')}
            emptyText={t('common.messages.noPods')}
            ageLabel={t('common.fields.age')}
          />
          <HelmReleaseTextCard
            title={t('helm.tabs.notes')}
            content={release.spec?.notes}
          />
        </div>

        <div className="space-y-3">
          <CompactRelatedResourcesCard
            resources={relatedResources}
            isLoading={false}
          />
          <HelmReleaseTextCard
            title={t('common.fields.description')}
            content={release.spec?.description}
          />
          {Object.keys(annotations).length > 0 ? (
            <MetadataListCard
              title="common.fields.annotations"
              entries={annotations}
            />
          ) : null}
        </div>
      </div>
    </div>
  )
}

function HelmReleaseSummaryGrid({ release }: { release: HelmRelease }) {
  const { t } = useTranslation()
  const chartName = release.spec?.chartName || release.spec?.chart || '-'
  const chartVersion = release.spec?.chartVersion || '-'
  const status = release.status?.status || '-'

  return (
    <div className="grid gap-3 md:grid-cols-2 @4xl/helmrelease-overview:grid-cols-6">
      <WorkloadSummaryCard
        label={t('common.fields.status')}
        value={
          <span className="inline-flex min-w-0 items-center gap-2">
            <PodStatusIcon
              status={helmStatusToPodStatus(status)}
              className="size-4 shrink-0"
            />
            <span className="truncate">{status}</span>
          </span>
        }
      />
      <WorkloadSummaryCard
        label={t('helm.fields.chart')}
        value={chartName}
        detail={
          <HelmReleaseChartVersionDetail
            chartName={release.spec?.chartName || ''}
            currentVersion={chartVersion}
          />
        }
      />
      <WorkloadSummaryCard
        label={t('helm.fields.appVersion')}
        value={release.spec?.appVersion || '-'}
      />
      <WorkloadSummaryCard
        label={t('common.fields.revision')}
        value={release.spec?.revision || '-'}
      />
      <WorkloadSummaryCard
        label={t('helm.fields.lastDeployed')}
        value={
          release.status?.lastDeployed
            ? t('common.messages.timeAgo', {
                time: getAge(release.status.lastDeployed),
              })
            : '-'
        }
        detail={
          release.status?.lastDeployed
            ? formatDate(release.status.lastDeployed)
            : '-'
        }
      />
      <WorkloadSummaryCard
        label={t('helm.fields.firstDeployed')}
        value={
          release.status?.firstDeployed
            ? t('common.messages.timeAgo', {
                time: getAge(release.status.firstDeployed),
              })
            : '-'
        }
        detail={
          release.status?.firstDeployed
            ? formatDate(release.status.firstDeployed)
            : '-'
        }
      />
    </div>
  )
}

function HelmReleaseChartVersionDetail({
  chartName,
  currentVersion,
}: {
  chartName: string
  currentVersion: string
}) {
  const { t } = useTranslation()
  const canCheck = Boolean(
    chartName && currentVersion && currentVersion !== '-'
  )
  const chartsQuery = useHelmCharts({
    query: chartName,
    enabled: canCheck,
  })
  const managedChartCandidates = useMemo(
    () =>
      (chartsQuery.data?.items || []).filter(
        (chart) => chart.name === chartName
      ),
    [chartName, chartsQuery.data?.items]
  )
  const shouldSearchArtifactHub =
    canCheck && !chartsQuery.isLoading && managedChartCandidates.length === 0
  const artifactHubQuery = useArtifactHubCharts({
    query: chartName,
    verifiedPublisher: false,
    limit: 20,
    enabled: shouldSearchArtifactHub,
  })
  const artifactHubCandidates = useMemo(
    () =>
      (artifactHubQuery.data?.items || []).filter(
        (chart) => chart.name === chartName
      ),
    [artifactHubQuery.data?.items, chartName]
  )
  const candidates =
    managedChartCandidates.length > 0
      ? managedChartCandidates
      : artifactHubCandidates
  const latestVersion = candidates.length === 1 ? candidates[0].version : ''
  const hasNewVersion =
    latestVersion &&
    latestVersion !== currentVersion &&
    !isVersionAtLeast(currentVersion, latestVersion)

  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <span className="truncate tabular-nums">{currentVersion}</span>
      {hasNewVersion ? (
        <Badge
          variant="outline"
          className="shrink-0 border-amber-500/30 bg-amber-500/10 font-normal text-amber-700 dark:text-amber-300"
        >
          {t('helm.messages.newVersionAvailable', {
            version: latestVersion,
          })}
        </Badge>
      ) : null}
    </span>
  )
}

function HelmReleaseTextCard({
  title,
  content,
}: {
  title: string
  content?: string
}) {
  if (!content) {
    return null
  }

  return (
    <Card className="gap-0 overflow-hidden rounded-lg border-border/70 py-0 shadow-none">
      <CardHeader className="px-3 py-2 !pb-2">
        <CardTitle className="text-balance text-sm">{title}</CardTitle>
      </CardHeader>
      <CardContent className="px-3 pb-2 pt-0">
        <pre className="m-0 whitespace-pre-wrap break-words text-sm leading-5 text-foreground/70">
          {content}
        </pre>
      </CardContent>
    </Card>
  )
}
