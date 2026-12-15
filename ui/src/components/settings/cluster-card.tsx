import {
  IconAlertTriangle,
  IconArrowRight,
  IconDots,
  IconEdit,
  IconKey,
  IconRotate,
  IconServer,
  IconTrash,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Cluster } from '@/types/api'
import type { ClusterOverviewSummary } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { getClusterHealth } from './cluster-health'
import { ClusterScaleGrid } from './cluster-scale'
import { ClusterStatus } from './cluster-status'

interface ClusterCardProps {
  cluster: Cluster
  summary?: ClusterOverviewSummary
  isCurrent: boolean
  isSwitching: boolean
  onEnter: (cluster: Cluster) => void
  onEdit: (cluster: Cluster) => void
  onRotateToken: (cluster: Cluster) => void
  onRevokeToken: (cluster: Cluster) => void
  onDelete: (cluster: Cluster) => void
}

export function ClusterCard({
  cluster,
  summary,
  isCurrent,
  isSwitching,
  onEnter,
  onEdit,
  onRotateToken,
  onRevokeToken,
  onDelete,
}: ClusterCardProps) {
  const { t } = useTranslation()
  const health = getClusterHealth(cluster)

  const typeLabel = cluster.clusterAgent
    ? t('clusterManagement.type.clusterAgent', 'Cluster Agent')
    : cluster.inCluster
      ? t('clusterManagement.type.inCluster', 'In-Cluster')
      : t('clusterManagement.type.external', 'External')

  const version =
    cluster.clusterAgent && !cluster.connected ? '-' : cluster.version || '-'

  return (
    <div
      data-cluster-name={cluster.name}
      className={`group bg-card relative flex flex-col justify-between overflow-hidden rounded-xl border p-4 transition-colors ${
        isCurrent
          ? 'border-foreground/25 ring-foreground/10 ring-1'
          : 'hover:border-foreground/20'
      }`}
    >
      <div className="flex items-start justify-between gap-3">
        <ClusterStatus cluster={cluster} />
        <div className="flex shrink-0 items-center gap-1.5">
          {cluster.isDefault && (
            <Badge variant="secondary" className="text-xs">
              {t('clusterManagement.default', 'Default')}
            </Badge>
          )}
          <Badge variant="outline" className="text-xs">
            {typeLabel}
          </Badge>
        </div>
      </div>

      <div className="mt-3 min-w-0">
        <div className="flex items-center gap-2">
          <IconServer className="text-muted-foreground/70 size-4 shrink-0" />
          <h3 className="truncate text-lg leading-tight font-semibold">
            {cluster.name}
          </h3>
        </div>
        <p className="text-muted-foreground mt-1 line-clamp-1 min-h-5 text-sm">
          {cluster.description || '\u00a0'}
        </p>
      </div>

      {cluster.error && (
        <Tooltip>
          <TooltipTrigger asChild>
            <p className="text-destructive mt-2 line-clamp-1 flex items-center gap-1 text-xs">
              <IconAlertTriangle className="size-3.5 shrink-0" />
              {cluster.error}
            </p>
          </TooltipTrigger>
          <TooltipContent>
            <p className="max-w-xs break-all">{cluster.error}</p>
          </TooltipContent>
        </Tooltip>
      )}

      <div className="text-muted-foreground mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 font-mono text-xs">
        <span>
          <span className="text-muted-foreground/70">
            {t('common.fields.version', 'Version')}
          </span>{' '}
          {version}
        </span>
        {cluster.clusterAgent && cluster.clusterAgentVersion && (
          <span>
            <span className="text-muted-foreground/70">Agent</span>{' '}
            {cluster.clusterAgentVersion}
          </span>
        )}
        {cluster.prometheusURL && (
          <span className="text-muted-foreground/70">Prometheus</span>
        )}
      </div>

      <ClusterScaleGrid summary={summary} className="mt-3" />

      {health === 'error' && summary?.error && (
        <p className="text-muted-foreground mt-1.5 line-clamp-1 text-xs">
          {summary.error}
        </p>
      )}

      <div className="mt-4 flex items-center justify-between border-t pt-3">
        <Button
          variant={isCurrent ? 'secondary' : 'ghost'}
          size="sm"
          className="gap-1.5 px-2"
          disabled={!cluster.enabled || isSwitching}
          onClick={() => onEnter(cluster)}
        >
          {isCurrent
            ? t('clusterManagement.current', 'Current cluster')
            : t('clusterManagement.enter', 'Open')}
          <IconArrowRight className="size-3.5" />
        </Button>

        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="size-8"
              aria-label={t('common.actions.more', 'More actions')}
            >
              <IconDots className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-44">
            <DropdownMenuItem onClick={() => onEdit(cluster)}>
              <IconEdit className="size-4" />
              {t('common.actions.edit', 'Edit')}
            </DropdownMenuItem>
            {cluster.clusterAgent && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={() => onRotateToken(cluster)}>
                  <IconRotate className="size-4" />
                  {t('clusterManagement.actions.rotateToken', 'Rotate Token')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  onClick={() => onRevokeToken(cluster)}
                  className="text-destructive focus:text-destructive"
                >
                  <IconKey className="size-4" />
                  {t('clusterManagement.actions.revokeToken', 'Revoke Token')}
                </DropdownMenuItem>
              </>
            )}
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => onDelete(cluster)}
              className="text-destructive focus:text-destructive"
            >
              <IconTrash className="size-4" />
              {t('common.actions.delete', 'Delete')}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  )
}
