import {
  IconAlertTriangle,
  IconArrowRight,
  IconServer,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'

import { useClusterOverview } from '@/lib/api'
import { setCurrentCluster } from '@/lib/current-cluster'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ClusterScaleGrid } from '@/components/settings/cluster-scale'

export function MultiClusterOverviewPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()

  const { data, isLoading, isError, error } = useClusterOverview()

  const openCluster = (name: string) => {
    setCurrentCluster(name)
    navigate('/')
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">
          {t('nav.multiCluster', 'Clusters')}
        </h1>
        <p className="text-muted-foreground mt-1 text-sm">
          {t(
            'multiCluster.description',
            'Aggregated scale and reachability for every cluster you can access. Numbers refresh every minute.'
          )}
        </p>
      </div>

      {isLoading && (
        <div className="text-muted-foreground py-16 text-center text-sm">
          <div className="border-primary mx-auto mb-4 size-8 animate-spin rounded-full border-2 border-b-transparent" />
          {t('common.messages.loading', 'Loading...')}
        </div>
      )}

      {isError && (
        <p role="alert" className="text-destructive text-sm">
          {(error as Error)?.message}
        </p>
      )}

      {data && data.length === 0 && (
        <div className="text-muted-foreground py-16 text-center">
          <IconServer className="mx-auto mb-4 h-12 w-12 opacity-50" />
          <p>{t('multiCluster.empty', 'No accessible clusters yet.')}</p>
        </div>
      )}

      {data && data.length > 0 && (
        <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
          {data.map((cluster) => {
            const reachable = cluster.status === 'ok'
            return (
              <div
                key={cluster.name}
                className="bg-card flex flex-col rounded-xl border p-4 transition-colors hover:border-foreground/20"
              >
                <div className="flex items-start justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-2">
                    <span
                      aria-hidden
                      className={`size-2 shrink-0 rounded-full ring-4 ${
                        reachable
                          ? 'bg-emerald-500 ring-emerald-500/15'
                          : 'bg-red-500 ring-red-500/15'
                      }`}
                    />
                    <span className="text-muted-foreground truncate text-xs font-medium">
                      {reachable
                        ? t('multiCluster.reachable', 'Reachable')
                        : t('multiCluster.unreachable', 'Unreachable')}
                    </span>
                  </span>
                  {cluster.version && (
                    <Badge
                      variant="outline"
                      className="text-muted-foreground shrink-0 font-mono text-xs"
                    >
                      {cluster.version}
                    </Badge>
                  )}
                </div>

                <div className="mt-3 min-w-0">
                  <h2 className="truncate text-lg leading-tight font-semibold">
                    {cluster.name}
                  </h2>
                  {cluster.error ? (
                    <p className="text-destructive mt-1 line-clamp-1 flex items-center gap-1 text-xs">
                      <IconAlertTriangle className="size-3.5 shrink-0" />
                      {cluster.error}
                    </p>
                  ) : (
                    <p className="text-muted-foreground mt-1 text-sm">
                      {t('multiCluster.healthy', 'All clusters reporting.')}
                    </p>
                  )}
                </div>

                <ClusterScaleGrid summary={cluster} className="mt-3" />

                <div className="mt-4 border-t pt-3">
                  <Button
                    variant="outline"
                    size="sm"
                    className="w-full gap-1.5"
                    onClick={() => openCluster(cluster.name)}
                  >
                    {t('multiCluster.openCluster', 'Open cluster')}
                    <IconArrowRight className="size-3.5" />
                  </Button>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
