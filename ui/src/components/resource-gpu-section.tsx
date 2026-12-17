import { useMemo } from 'react'
import { IconCpu } from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { apiClient } from '@/lib/api-client'
import {
  cardOwners,
  fetchGPUNodes,
  gpuWorkloadLabel,
  type CardOwner,
  type CardTelemetry,
  type Card as GpuCard,
  type MIGProfileSummary,
  type NodeTelemetrySummary,
} from '@/lib/api/gpu'
import { getResourceDetailPath } from '@/lib/resource-metadata'
import { useCluster } from '@/hooks/use-cluster'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type {
  DiagnosisFinding,
  DiagnosisReport,
} from '@/components/gpu-diagnosis'
import { GpuHistoryChart } from '@/components/gpu-history-chart'

const utilizationTone = (ratio: number) =>
  ratio >= 0.9
    ? 'bg-destructive'
    : ratio >= 0.7
      ? 'bg-amber-500'
      : 'bg-emerald-500'

const tempTone = (celsius: number) =>
  celsius >= 90 ? 'text-destructive' : celsius >= 80 ? 'text-amber-600' : ''

const formatGiB = (mib: number) => `${(mib / 1024).toFixed(1)} GiB`

/** Live DCGM bars for one card: SM utilization, framebuffer, temperature,
 * power and an Xid alarm badge. Renders nothing without a telemetry object. */
export function GpuCardTelemetry({ telemetry }: { telemetry: CardTelemetry }) {
  const { t } = useTranslation()
  const memRatio =
    telemetry.memTotalMiB > 0
      ? Math.min(telemetry.memUsedMiB / telemetry.memTotalMiB, 1)
      : 0
  return (
    <div className="mt-1.5 space-y-1.5">
      <div className="flex items-center gap-2">
        <span className="w-20 shrink-0 text-[10px] text-muted-foreground">
          {t('gpu.telemetry.util')}
        </span>
        <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
          <div
            className={`h-full rounded-full ${utilizationTone(
              telemetry.utilPct / 100
            )}`}
            style={{ width: `${Math.min(telemetry.utilPct, 100)}%` }}
          />
        </div>
        <span className="w-10 shrink-0 text-right font-mono text-[10px] tabular-nums">
          {Math.round(telemetry.utilPct)}%
        </span>
      </div>
      <div className="flex items-center gap-2">
        <span className="w-20 shrink-0 text-[10px] text-muted-foreground">
          {t('gpu.telemetry.mem')}
        </span>
        <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
          <div
            className={`h-full rounded-full ${utilizationTone(memRatio)}`}
            style={{ width: `${Math.round(memRatio * 100)}%` }}
          />
        </div>
        <span
          className="shrink-0 font-mono text-[10px] tabular-nums"
          title={t('gpu.telemetry.memBar', {
            used: formatGiB(telemetry.memUsedMiB),
            total: formatGiB(telemetry.memTotalMiB),
          })}
        >
          {formatGiB(telemetry.memUsedMiB)} / {formatGiB(telemetry.memTotalMiB)}
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[10px] text-muted-foreground">
        <span className={`tabular-nums ${tempTone(telemetry.tempCelsius)}`}>
          {t('gpu.telemetry.temp', {
            value: Math.round(telemetry.tempCelsius),
          })}
        </span>
        <span className="tabular-nums">
          {t('gpu.telemetry.power', {
            value: Math.round(telemetry.powerWatts),
          })}
        </span>
        {telemetry.xidErrors > 0 ? (
          <Badge variant="destructive" className="text-[10px]">
            {t('gpu.telemetry.xid', { count: Math.round(telemetry.xidErrors) })}
          </Badge>
        ) : null}
      </div>
    </div>
  )
}

/**
 * One card as a detail row: MIG badge, every owner (shared cards included,
 * each linking to its pod), attribution and live telemetry. Shared by the GPU
 * page node cards and the Pod/Node detail embeds.
 */
export function GpuCardRow({
  nodeName,
  card,
  highlight,
  showNode = false,
}: {
  nodeName: string
  card: GpuCard
  highlight?: { namespace: string; pod: string }
  showNode?: boolean
}) {
  const { t } = useTranslation()
  const owners = cardOwners(card)
  const shared = card.shared || owners.length > 1

  return (
    <div className="rounded-md border bg-muted/20 px-2.5 py-2 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono font-medium">
          <span className="text-muted-foreground">#{card.index}</span>
          {showNode ? (
            <Link
              to={getResourceDetailPath('nodes', nodeName)}
              className="ml-1.5 hover:underline"
            >
              {nodeName}
            </Link>
          ) : null}
        </span>
        {card.model ? (
          <span className="text-muted-foreground">{card.model}</span>
        ) : null}
        {card.migProfile ? (
          <Badge variant="outline" className="text-[10px] font-mono">
            {t('gpu.resource.mig', { profile: card.migProfile })}
          </Badge>
        ) : null}
        {shared ? (
          <Badge
            variant="outline"
            className="border-amber-500/50 text-[10px] text-amber-600"
            title={t('gpu.card.sharedHint', { count: owners.length })}
          >
            {t('gpu.card.shared', { count: owners.length })}
          </Badge>
        ) : null}
        {owners.length > 0 ? (
          <Badge
            variant={card.attribution === 'uuid' ? 'secondary' : 'outline'}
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
        ) : null}
      </div>

      {owners.length > 0 ? (
        <ul className="mt-1.5 space-y-1">
          {owners.map((owner: CardOwner) => {
            const mine =
              highlight &&
              owner.pod === highlight.pod &&
              owner.namespace === highlight.namespace
            return (
              <li
                key={`${owner.namespace}/${owner.pod}/${owner.container ?? ''}`}
                className="flex items-center justify-between gap-2"
              >
                <span className="min-w-0 truncate">
                  <Link
                    to={getResourceDetailPath(
                      'pods',
                      owner.pod,
                      owner.namespace
                    )}
                    className={`truncate font-mono hover:underline ${
                      mine ? 'font-medium text-primary' : ''
                    }`}
                    title={(owner.workload?.chain ?? []).join(' <- ')}
                  >
                    {gpuWorkloadLabel(owner) ||
                      `${owner.namespace}/${owner.pod}`}
                  </Link>
                  <span className="block truncate text-[10px] text-muted-foreground">
                    {owner.namespace}/{owner.pod}
                  </span>
                </span>
                {owner.vgpu ? (
                  <Badge variant="outline" className="shrink-0 text-[10px]">
                    vGPU
                  </Badge>
                ) : null}
              </li>
            )
          })}
        </ul>
      ) : (
        <p className="mt-1 text-[10px] text-muted-foreground">
          {t('gpu.card.idle')}
        </p>
      )}

      {card.telemetry ? <GpuCardTelemetry telemetry={card.telemetry} /> : null}
    </div>
  )
}

const severityBadgeTone: Record<string, string> = {
  critical: 'border-transparent bg-destructive text-white',
  warning: 'border-amber-500/50 text-amber-600',
  info: '',
}

/** One node's live DCGM roll-up: average utilization, peak temperature, total
 * power and framebuffer usage, sized for a node card header. */
export function GpuNodeTelemetrySummary({
  summary,
}: {
  summary: NodeTelemetrySummary
}) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-muted-foreground tabular-nums">
      <span>
        {t('gpu.node.telemetry.avgUtil', {
          value: Math.round(summary.avgUtilPct),
        })}
      </span>
      <span className={tempTone(summary.maxTempCelsius)}>
        {t('gpu.node.telemetry.maxTemp', {
          value: Math.round(summary.maxTempCelsius),
        })}
      </span>
      <span>
        {t('gpu.node.telemetry.totalPower', {
          value: Math.round(summary.totalPowerWatts),
        })}
      </span>
      <span>
        {t('gpu.node.telemetry.mem', {
          used: formatGiB(summary.memUsedMiB),
          total: formatGiB(summary.memTotalMiB),
        })}
      </span>
    </div>
  )
}

/** MIG slice quota badges, one per nvidia.com/mig-* resource the node hosts. */
export function GpuMigProfiles({
  profiles,
}: {
  profiles: MIGProfileSummary[]
}) {
  const { t } = useTranslation()
  if (profiles.length === 0) return null
  return (
    <div className="flex flex-wrap gap-1">
      {profiles.map((profile) => (
        <Badge
          key={profile.profile}
          variant="outline"
          className="font-mono text-[10px]"
          title={t('gpu.node.migHint', {
            allocated: profile.allocated,
            capacity: profile.capacity,
            available: profile.available,
          })}
        >
          {profile.profile} {profile.allocated}/{profile.capacity}
        </Badge>
      ))}
    </div>
  )
}

/** Compact causal findings matched to the viewed pod or node. */
function GpuFindingsCard({
  findings,
  context,
}: {
  findings: DiagnosisFinding[]
  context: 'pod' | 'node'
}) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="flex items-center justify-between gap-2 text-sm">
          <span className="flex items-center gap-2">
            {t('gpu.resource.findingsTitle')}
            <Badge variant="secondary" className="text-[10px]">
              {findings.length}
            </Badge>
          </span>
          <Button asChild variant="outline" size="sm" className="h-7 px-2">
            <Link to="/gpu">{t('gpu.resource.openGpu')}</Link>
          </Button>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {findings.slice(0, 5).map((finding) => {
          const codeTitle = t(`gpu.diagnosis.codes.${finding.code}.title`, {
            defaultValue: finding.code,
          })
          return (
            <div
              key={finding.id}
              className="rounded-md border bg-muted/20 px-2.5 py-2 text-xs"
            >
              <div className="flex flex-wrap items-center gap-2">
                <Badge
                  variant="outline"
                  className={`text-[10px] ${severityBadgeTone[finding.severity] ?? ''}`}
                >
                  {t(`gpu.diagnosis.severities.${finding.severity}`, {
                    defaultValue: finding.severity,
                  })}
                </Badge>
                <span className="font-medium">{codeTitle}</span>
                {finding.rootCauseCategory ? (
                  <Badge variant="outline" className="text-[10px]">
                    {t(
                      `gpu.diagnosis.rootCauses.${finding.rootCauseCategory}`,
                      { defaultValue: finding.rootCauseCategory }
                    )}
                  </Badge>
                ) : null}
                {(finding.xids ?? []).map((xid) => (
                  <Badge
                    key={xid}
                    variant="outline"
                    className="border-destructive/50 font-mono text-[10px] text-destructive"
                  >
                    Xid {xid}
                  </Badge>
                ))}
                {context === 'node' && finding.pod ? (
                  <span className="font-mono text-[10px] text-muted-foreground">
                    {finding.namespace ? `${finding.namespace}/` : ''}
                    {finding.pod}
                  </span>
                ) : null}
              </div>
              {finding.advice ? (
                <p className="mt-1 text-muted-foreground">{finding.advice}</p>
              ) : null}
            </div>
          )
        })}
        {findings.length > 5 ? (
          <Button asChild variant="ghost" size="sm" className="h-7 px-2">
            <Link to="/gpu">
              {t('gpu.resource.moreFindings', { count: findings.length - 5 })}
            </Link>
          </Button>
        ) : null}
      </CardContent>
    </Card>
  )
}

// Shared diagnosis read: same key as the GPU page so the embed reuses its
// cache instead of refetching the whole report per detail view.
function useGpuDiagnosis(enabled: boolean) {
  const { currentCluster } = useCluster()
  return useQuery({
    queryKey: ['gpu', 'diagnosis', currentCluster],
    queryFn: ({ signal }) =>
      apiClient.get<DiagnosisReport>('/gpu/diagnosis', { signal }),
    enabled,
    refetchInterval: 30_000,
    retry: false,
  })
}

/**
 * GPU context for a pod detail page: the physical cards / MIG slices the pod
 * holds (with live telemetry) plus causal findings that name this pod.
 * CPU-only pods render nothing at all.
 */
export function PodGpuSection({
  namespace,
  pod,
}: {
  namespace: string
  pod: string
}) {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()
  const enabled = !!currentCluster

  const nodesQuery = useQuery({
    queryKey: ['gpu', 'nodes', currentCluster, 'pod', namespace, pod],
    queryFn: ({ signal }) =>
      fetchGPUNodes(currentCluster ?? '', { namespace, pod }, signal),
    enabled,
    refetchInterval: 30_000,
    retry: false,
  })
  const diagnosisQuery = useGpuDiagnosis(enabled)

  const assignments = useMemo(() => {
    const out: { nodeName: string; card: GpuCard }[] = []
    for (const node of nodesQuery.data ?? []) {
      for (const card of node.cards ?? []) {
        if (
          cardOwners(card).some(
            (owner) => owner.pod === pod && owner.namespace === namespace
          )
        ) {
          out.push({ nodeName: node.name, card })
        }
      }
    }
    return out
  }, [nodesQuery.data, namespace, pod])

  const findings = useMemo(
    () =>
      (diagnosisQuery.data?.findings ?? []).filter(
        (finding) =>
          finding.pod === pod &&
          (!finding.namespace || finding.namespace === namespace)
      ),
    [diagnosisQuery.data, namespace, pod]
  )

  if (assignments.length === 0 && findings.length === 0) return null

  return (
    <>
      {assignments.length > 0 ? (
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-sm">
              <IconCpu className="h-4 w-4 text-muted-foreground" />
              {t('gpu.resource.podTitle')}
            </CardTitle>
            <p className="text-xs text-muted-foreground">
              {t('gpu.resource.podDescription')}
            </p>
          </CardHeader>
          <CardContent className="space-y-2">
            {assignments.map(({ nodeName, card }) => (
              <GpuCardRow
                key={`${nodeName}/${card.index}`}
                nodeName={nodeName}
                card={card}
                highlight={{ namespace, pod }}
                showNode
              />
            ))}
          </CardContent>
        </Card>
      ) : null}
      {findings.length > 0 ? (
        <GpuFindingsCard findings={findings} context="pod" />
      ) : null}
    </>
  )
}

/**
 * GPU context for a node detail page: MIG quota, telemetry summary, per-card
 * occupancy with every owner, matching causal findings and a compact history
 * chart. CPU-only nodes render nothing at all.
 */
export function NodeGpuSection({ node: nodeName }: { node: string }) {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()
  const enabled = !!currentCluster

  const nodesQuery = useQuery({
    queryKey: ['gpu', 'nodes', currentCluster, 'node', nodeName],
    queryFn: ({ signal }) =>
      fetchGPUNodes(currentCluster ?? '', { node: nodeName }, signal),
    enabled,
    refetchInterval: 30_000,
    retry: false,
  })
  const diagnosisQuery = useGpuDiagnosis(enabled)

  const node = (nodesQuery.data ?? [])[0]
  const findings = useMemo(
    () =>
      (diagnosisQuery.data?.findings ?? []).filter(
        (finding) => finding.node === nodeName
      ),
    [diagnosisQuery.data, nodeName]
  )

  if (!node && findings.length === 0) return null

  const cards = node?.cards ?? []
  const detailCards = cards.filter(
    (card) => cardOwners(card).length > 0 || card.telemetry || card.migProfile
  )
  const summary = node?.telemetrySummary

  return (
    <>
      {node ? (
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-sm">
              <IconCpu className="h-4 w-4 text-muted-foreground" />
              {t('gpu.resource.nodeTitle')}
            </CardTitle>
            <p className="text-xs text-muted-foreground">
              {t('gpu.resource.nodeDescription')}
            </p>
          </CardHeader>
          <CardContent className="space-y-3">
            <GpuMigProfiles profiles={node.migProfiles ?? []} />

            {summary ? <GpuNodeTelemetrySummary summary={summary} /> : null}

            {detailCards.length > 0 ? (
              <div className="space-y-2">
                {detailCards.map((card) => (
                  <GpuCardRow
                    key={card.index}
                    nodeName={nodeName}
                    card={card}
                  />
                ))}
              </div>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t('gpu.node.allIdle')}
              </p>
            )}
          </CardContent>
        </Card>
      ) : null}
      {findings.length > 0 ? (
        <GpuFindingsCard findings={findings} context="node" />
      ) : null}
      <GpuHistoryChart cluster={currentCluster ?? ''} node={nodeName} />
    </>
  )
}
