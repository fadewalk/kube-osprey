import { useTranslation } from 'react-i18next'

import { Cluster } from '@/types/api'

export type ClusterHealth = 'connected' | 'waiting' | 'disabled' | 'error'

export function getClusterHealth(cluster: Cluster): ClusterHealth {
  if (!cluster.enabled) return 'disabled'
  if (cluster.error) return 'error'
  if (cluster.clusterAgent && !cluster.connected) return 'waiting'
  return 'connected'
}

export const clusterHealthDotClass: Record<ClusterHealth, string> = {
  connected: 'bg-emerald-500',
  waiting: 'bg-amber-500',
  disabled: 'bg-zinc-400',
  error: 'bg-red-500',
}

export const clusterHealthRingClass: Record<ClusterHealth, string> = {
  connected: 'ring-emerald-500/15',
  waiting: 'ring-amber-500/15',
  disabled: 'ring-zinc-400/15',
  error: 'ring-red-500/15',
}

export function useClusterHealthLabel() {
  const { t } = useTranslation()
  return (health: ClusterHealth) =>
    ({
      connected: t('clusterManagement.health.connected', 'Connected'),
      waiting: t('clusterManagement.health.waiting', 'Waiting for agent'),
      disabled: t('clusterManagement.health.disabled', 'Disabled'),
      error: t('clusterManagement.health.error', 'Connection error'),
    })[health]
}
