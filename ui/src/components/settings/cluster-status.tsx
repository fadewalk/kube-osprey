import { Cluster } from '@/types/api'

import {
  clusterHealthDotClass,
  clusterHealthRingClass,
  getClusterHealth,
  useClusterHealthLabel,
} from './cluster-health'

export function ClusterStatus({ cluster }: { cluster: Cluster }) {
  const health = getClusterHealth(cluster)
  const label = useClusterHealthLabel()(health)
  return (
    <span className="flex min-w-0 items-center gap-2">
      <span
        aria-hidden
        className={`size-2 shrink-0 rounded-full ring-4 ${clusterHealthDotClass[health]} ${clusterHealthRingClass[health]}`}
      />
      <span className="text-muted-foreground truncate text-xs font-medium">
        {label}
      </span>
    </span>
  )
}
