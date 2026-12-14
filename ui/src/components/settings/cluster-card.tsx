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

type ClusterHealth = 'connected' | 'waiting' | 'disabled' | 'error'

function getClusterHealth(cluster: Cluster): ClusterHealth {
  if (!cluster.enabled) return 'disabled'
  if (cluster.error) return 'error'
  if (cluster.clusterAgent && !cluster.connected) return 'waiting'
  return 'connected'
}

const healthDotClass: Record<ClusterHealth, string> = {
  connected: 'bg-emerald-500',
  waiting: 'bg-amber-500',
  disabled: 'bg-zinc-400',
  error: 'bg-red-500',
}

const healthRingClass: Record<ClusterHealth, string> = {
  connected: 'ring-emerald-500/15',
  waiting: 'ring-amber-500/15',
  disabled: 'ring-zinc-400/15',
  error: 'ring-red-500/15',
}

interface ClusterCardProps {
  cluster: Cluster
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

  const healthLabel = {
    connected: t('clusterManagement.health.connected', 'Connected'),
    waiting: t('clusterManagement.health.waiting', 'Waiting for agent'),
    disabled: t('clusterManagement.health.disabled', 'Disabled'),
    error: t('clusterManagement.health.error', 'Connection error'),
  }[health]

  const typeLabel = cluster.clusterAgent
    ? t('clusterManagement.type.clusterAgent', 'Cluster Agent')
    : cluster.inCluster
      ? t('clusterManagement.type.inCluster', 'In-Cluster')
      : t('clusterManagement.type.external', 'External')

  const version =
    cluster.clusterAgent && !cluster.connected ? '-' : cluster.version || '-'

  return (
    <div
      className={`group relative flex flex-col justify-between overflow-hidden rounded-xl border bg-card p-4 transition-colors ${
        isCurrent
          ? 'border-foreground/25 ring-1 ring-foreground/10'
          : 'hover:border-foreground/20'
      }`}
    >
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <span
            aria-hidden
            className={`size-2 shrink-0 rounded-full ring-4 ${healthDotClass[health]} ${healthRingClass[health]}`}
          />
          <span className="text-muted-foreground truncate text-xs font-medium">
            {healthLabel}
          </span>
        </div>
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
        <p className="text-muted-foreground mt-1 min-h-5 truncate text-sm">
          {cluster.description || '\u00a0'}
        </p>
      </div>

      {cluster.error && (
        <Tooltip>
          <TooltipTrigger asChild>
            <p className="mt-2 line-clamp-1 flex items-center gap-1 text-xs text-destructive">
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
