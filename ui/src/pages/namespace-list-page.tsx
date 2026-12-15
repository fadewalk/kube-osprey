import { useMemo } from 'react'
import { createColumnHelper } from '@tanstack/react-table'
import { Namespace } from 'kubernetes-types/core/v1'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { useResources } from '@/lib/api'
import { createSearchFilter } from '@/lib/k8s'
import { getAge } from '@/lib/utils'
import { ResourceTable } from '@/components/resource-table'

const filter = createSearchFilter<Namespace>((ns) => ns.metadata?.name)

const columnHelper = createColumnHelper<Namespace>()

interface PodStat {
  total: number
  running: number
  failing: number
}

export function NamespaceListPage() {
  const { t } = useTranslation()

  // One cluster-wide pod query keeps the namespace list from firing N
  // per-namespace requests, and gives every row the same snapshot. reduce
  // trims spec/metadata we do not read here.
  const { data: pods } = useResources('pods', undefined, { reduce: true })

  const podStats = useMemo(() => {
    const stats = new Map<string, PodStat>()
    for (const pod of pods || []) {
      const namespace = pod.metadata?.namespace
      if (!namespace) continue

      const entry = stats.get(namespace) || { total: 0, running: 0, failing: 0 }
      const statuses = pod.status?.containerStatuses || []
      const failing =
        pod.status?.phase === 'Failed' ||
        pod.metadata?.deletionTimestamp !== undefined ||
        statuses.some((container) => container.ready === false)

      entry.total += 1
      if (pod.status?.phase === 'Running' && !failing) entry.running += 1
      if (failing) entry.failing += 1
      stats.set(namespace, entry)
    }
    return stats
  }, [pods])

  const columns = useMemo(
    () => [
      columnHelper.accessor('metadata.name', {
        header: t('common.fields.name'),
        cell: ({ row }) => (
          <div className="font-medium app-link">
            <Link to={`/namespaces/${row.original.metadata!.name}`}>
              {row.original.metadata!.name}
            </Link>
          </div>
        ),
      }),
      columnHelper.accessor(
        (row) => podStats.get(row.metadata?.name || '')?.total ?? -1,
        {
          id: 'pods',
          header: t('nav.pods', 'Pods'),
          cell: ({ row }) => {
            const stat = podStats.get(row.original.metadata?.name || '')
            if (!stat) {
              return <span className="text-muted-foreground">-</span>
            }
            const healthy = stat.running === stat.total
            return (
              <div className="flex items-center gap-2">
                <span
                  aria-hidden
                  className={`size-1.5 shrink-0 rounded-full ${
                    healthy ? 'bg-emerald-500' : 'bg-amber-500'
                  }`}
                />
                <span className="font-mono text-xs tabular-nums">
                  {stat.running}/{stat.total}
                </span>
                {stat.failing > 0 && (
                  <span className="text-destructive text-xs tabular-nums">
                    {stat.failing} {t('status.error', 'Error')}
                  </span>
                )}
              </div>
            )
          },
        }
      ),
      columnHelper.accessor('status.phase', {
        header: t('common.fields.status'),
        cell: ({ row }) => row.original.status!.phase || 'Unknown',
      }),
      columnHelper.accessor('metadata.creationTimestamp', {
        header: t('common.fields.created'),
        cell: ({ getValue }) => {
          return getAge(getValue() as string)
        },
      }),
    ],
    [t, podStats]
  )

  return (
    <ResourceTable
      enableYamlExport
      resourceName="Namespaces"
      columns={columns}
      clusterScope={true}
      searchQueryFilter={filter}
    />
  )
}
