import { useCallback, useMemo, useRef, useState } from 'react'
import {
  IconCopy,
  IconLayoutGrid,
  IconList,
  IconPlus,
  IconServer,
  IconUpload,
} from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Cluster } from '@/types/api'
import {
  ClusterCreateRequest,
  ClusterOverviewSummary,
  ClusterUpdateRequest,
  createCluster,
  deleteCluster,
  importClusters,
  revokeClusterAgentToken,
  rotateClusterAgentToken,
  updateCluster,
  useClusterList,
  useClusterOverview,
} from '@/lib/api'
import { useCluster } from '@/hooks/use-cluster'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { Action, ActionTable } from '@/components/action-table'
import { DeleteConfirmationDialog } from '@/components/delete-confirmation-dialog'

import { ClusterCard } from './cluster-card'
import { ClusterDialog } from './cluster-dialog'
import { ClusterImportDialog } from './cluster-import-dialog'
import { ClusterStatus } from './cluster-status'

const VIEW_STORAGE_KEY = 'kube-osprey:cluster-view'
type ClusterView = 'cards' | 'table'

function readStoredView(): ClusterView {
  try {
    return localStorage.getItem(VIEW_STORAGE_KEY) === 'table'
      ? 'table'
      : 'cards'
  } catch {
    return 'cards'
  }
}

export function ClusterManagement() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { currentCluster, setCurrentCluster, isSwitching, refreshClusters } =
    useCluster()

  const {
    data: clusters = [],
    isLoading,
    error,
  } = useClusterList({
    refetchInterval: 5000,
  })

  // Scale numbers come from the backend aggregation; they lag slightly behind
  // the 5s cluster status poll on purpose.
  const { data: overview } = useClusterOverview()
  const overviewByName = useMemo(() => {
    const map = new Map<string, ClusterOverviewSummary>()
    for (const summary of overview || []) map.set(summary.name, summary)
    return map
  }, [overview])

  const changeView = (next: ClusterView) => {
    setView(next)
    try {
      localStorage.setItem(VIEW_STORAGE_KEY, next)
    } catch {
      // Storage can be unavailable (private mode); the toggle still works.
    }
  }

  const [view, setView] = useState<ClusterView>(readStoredView)
  const [showClusterDialog, setShowClusterDialog] = useState(false)
  const [showImportDialog, setShowImportDialog] = useState(false)
  const [editingCluster, setEditingCluster] = useState<Cluster | null>(null)
  const [deletingCluster, setDeletingCluster] = useState<Cluster | null>(null)
  const [clusterAgentCommand, setClusterAgentCommand] = useState('')
  const [clusterAgentYaml, setClusterAgentYaml] = useState('')
  const [clusterAgentYamlError, setClusterAgentYamlError] = useState<
    string | null
  >(null)
  const [isClusterAgentYamlLoading, setIsClusterAgentYamlLoading] =
    useState(false)
  const [clusterAgentManifestURL, setClusterAgentManifestURL] = useState('')
  const [clusterAgentCopyError, setClusterAgentCopyError] = useState<
    'command' | 'yaml' | null
  >(null)
  const clusterAgentYamlRequestID = useRef(0)
  const [query, setQuery] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [statusFilter, setStatusFilter] = useState<
    'all' | 'healthy' | 'attention' | 'disabled'
  >('all')
  const [agentFilter, setAgentFilter] = useState<'all' | 'agent' | 'direct'>(
    'all'
  )

  const rotateMutation = useMutation({
    mutationFn: rotateClusterAgentToken,
    onSuccess: async (result) => {
      queryClient.invalidateQueries({ queryKey: ['cluster-list'] })
      toast.success(
        t('clusterManagement.messages.tokenRotated', 'Agent token rotated')
      )
      await presentAgentToken(result)
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t(
            'clusterManagement.messages.rotateError',
            'Failed to rotate agent token'
          )
      )
    },
  })

  const revokeMutation = useMutation({
    mutationFn: revokeClusterAgentToken,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['cluster-list'] })
      toast.success(
        t('clusterManagement.messages.tokenRevoked', 'Agent token revoked')
      )
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t(
            'clusterManagement.messages.revokeError',
            'Failed to revoke agent token'
          )
      )
    },
  })

  const presentAgentToken = useCallback(
    async (result: {
      clusterAgentServer?: string
      clusterAgentToken?: string
      clusterAgentPublicKey?: string
      clusterAgentManifestURL?: string
    }) => {
      if (!(
        result.clusterAgentServer &&
        result.clusterAgentToken &&
        result.clusterAgentPublicKey
      )) {
        return
      }
      setClusterAgentCopyError(null)
      setClusterAgentCommand(
        `kube-osprey cluster-agent --server='${result.clusterAgentServer}' --token='${result.clusterAgentToken}' --public-key='${result.clusterAgentPublicKey}'`
      )
      setClusterAgentYaml('')
      setClusterAgentYamlError(null)
      setClusterAgentManifestURL(result.clusterAgentManifestURL || '')
      setIsClusterAgentYamlLoading(true)
      const requestID = ++clusterAgentYamlRequestID.current
      try {
        if (!result.clusterAgentManifestURL)
          throw new Error('Missing manifest URL')
        const manifestURL = new URL(
          result.clusterAgentManifestURL,
          window.location.origin
        )
        const response = await fetch(
          `${manifestURL.pathname}${manifestURL.search}`,
          { cache: 'no-store' }
        )
        if (!response.ok) throw new Error(`HTTP ${response.status}`)
        const yaml = await response.text()
        if (requestID === clusterAgentYamlRequestID.current) {
          setClusterAgentYaml(yaml)
        }
      } catch {
        if (requestID === clusterAgentYamlRequestID.current) {
          setClusterAgentYamlError(
            t(
              'clusterManagement.clusterAgent.loadYamlError',
              'Failed to load YAML from the manifest URL.'
            )
          )
        }
      } finally {
        if (requestID === clusterAgentYamlRequestID.current) {
          setIsClusterAgentYamlLoading(false)
        }
      }
    },
    [t]
  )

  const createMutation = useMutation({
    mutationFn: createCluster,
    onSuccess: async (result, cluster) => {
      queryClient.invalidateQueries({ queryKey: ['cluster-list'] })
      void refreshClusters([cluster.name])
      toast.success(
        t('clusterManagement.messages.created', 'Cluster created successfully')
      )
      setShowClusterDialog(false)
      await presentAgentToken(result)
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t(
            'clusterManagement.messages.createError',
            'Failed to create cluster'
          )
      )
    },
  })

  const importMutation = useMutation({
    mutationFn: (config: string) => importClusters({ config }),
    onSuccess: async ({ importedCount }) => {
      await queryClient.invalidateQueries({
        queryKey: ['cluster-list'],
        refetchType: 'all',
      })
      const clusters = queryClient.getQueryData<Cluster[]>(['cluster-list'])!
      void refreshClusters(
        clusters
          .filter((cluster) => cluster.enabled)
          .map((cluster) => cluster.name)
      )
      toast.success(
        t(
          'clusterManagement.messages.imported',
          'Imported or updated {{count}} clusters successfully',
          { count: importedCount }
        )
      )
      setShowImportDialog(false)
    },
  })

  // Update cluster mutation
  const updateMutation = useMutation({
    mutationFn: ({ id, data }: { id: number; data: ClusterUpdateRequest }) =>
      updateCluster(id, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['cluster-list'] })
      toast.success(
        t('clusterManagement.messages.updated', 'Cluster updated successfully')
      )
      setShowClusterDialog(false)
      setEditingCluster(null)
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t(
            'clusterManagement.messages.updateError',
            'Failed to update cluster'
          )
      )
    },
  })

  // Delete cluster mutation
  const deleteMutation = useMutation({
    mutationFn: deleteCluster,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['cluster-list'] })
      toast.success(
        t('clusterManagement.messages.deleted', 'Cluster deleted successfully')
      )
      setDeletingCluster(null)
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t(
            'clusterManagement.messages.deleteError',
            'Failed to delete cluster'
          )
      )
    },
  })

  const handleSubmitCluster = (clusterData: ClusterCreateRequest) => {
    if (editingCluster) {
      // Update existing cluster - use the form data directly
      updateMutation.mutate({
        id: editingCluster.id,
        data: clusterData,
      })
    } else {
      // Create new cluster
      createMutation.mutate(clusterData)
    }
  }

  const handleDeleteCluster = () => {
    if (!deletingCluster) return
    deleteMutation.mutate(deletingCluster.id)
  }

  const typeLabel = useCallback(
    (cluster: Cluster) =>
      cluster.clusterAgent
        ? t('clusterManagement.type.clusterAgent', 'Cluster Agent')
        : cluster.inCluster
          ? t('clusterManagement.type.inCluster', 'In-Cluster')
          : t('clusterManagement.type.external', 'External'),
    [t]
  )

  const tableColumns = useMemo<ColumnDef<Cluster>[]>(
    () => [
      {
        accessorKey: 'name',
        meta: { sortable: true },
        header: t('common.fields.name', 'Name'),
        cell: ({ row }) => (
          <div className="flex items-center gap-2">
            <span className="font-medium">{row.original.name}</span>
            {row.original.isDefault && (
              <Badge variant="secondary" className="text-xs">
                {t('clusterManagement.default', 'Default')}
              </Badge>
            )}
          </div>
        ),
      },
      {
        id: 'status',
        header: t('common.fields.status', 'Status'),
        cell: ({ row }) => <ClusterStatus cluster={row.original} />,
      },
      {
        id: 'type',
        header: t('clusterManagement.dialog.type', 'Type'),
        cell: ({ row }) => (
          <span className="text-muted-foreground text-sm">
            {typeLabel(row.original)}
          </span>
        ),
      },
      {
        id: 'scale',
        header: t('clusterManagement.table.scale', 'Nodes / Pods'),
        cell: ({ row }) => {
          const summary = overviewByName.get(row.original.name)
          return (
            <span className="font-mono text-xs tabular-nums">
              {summary
                ? `${summary.readyNodes}/${summary.totalNodes} · ${summary.runningPods}/${summary.totalPods}`
                : '—'}
            </span>
          )
        },
      },
      {
        id: 'resources',
        header: t('clusterManagement.table.resources', 'Namespaces / Services'),
        cell: ({ row }) => {
          const summary = overviewByName.get(row.original.name)
          return (
            <span className="font-mono text-xs tabular-nums">
              {summary
                ? `${summary.totalNamespaces} · ${summary.totalServices}`
                : '—'}
            </span>
          )
        },
      },
      {
        accessorKey: 'version',
        meta: { sortable: true },
        header: t('common.fields.version', 'Version'),
        cell: ({ row }) => (
          <span className="text-muted-foreground font-mono text-xs">
            {row.original.version || '-'}
          </span>
        ),
      },
    ],
    [overviewByName, t, typeLabel]
  )

  const rowActions = useMemo<Action<Cluster>[]>(
    () => [
      {
        label: t('clusterManagement.enter', 'Open'),
        onClick: (cluster) => {
          void setCurrentCluster(cluster.name)
        },
        shouldDisable: (cluster) => !cluster.enabled,
      },
      {
        label: t('common.actions.edit', 'Edit'),
        onClick: (cluster) => {
          setEditingCluster(cluster)
          setShowClusterDialog(true)
        },
      },
      {
        label: t('clusterManagement.actions.rotateToken', 'Rotate Token'),
        onClick: (cluster) => rotateMutation.mutate(cluster.id),
        shouldDisable: (cluster) => !cluster.clusterAgent,
      },
      {
        label: t('clusterManagement.actions.revokeToken', 'Revoke Token'),
        onClick: (cluster) => revokeMutation.mutate(cluster.id),
        shouldDisable: (cluster) => !cluster.clusterAgent,
      },
      {
        label: t('common.actions.delete', 'Delete'),
        onClick: (cluster) => setDeletingCluster(cluster),
      },
    ],
    // Mutations are stable for the component lifetime.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rotateMutation.mutate, revokeMutation.mutate, setCurrentCluster, t]
  )

  if (isLoading) {
    return (
      <div className="flex items-center justify-center py-8">
        <div className="text-muted-foreground">
          {t('common.messages.loading', 'Loading...')}
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex items-center justify-center py-8">
        <div className="text-destructive">
          {t('clusterManagement.errors.loadFailed', 'Failed to load clusters')}
        </div>
      </div>
    )
  }

  const connectedCount = clusters.filter(
    (cluster) =>
      cluster.enabled &&
      !cluster.error &&
      (!cluster.clusterAgent || cluster.connected)
  ).length
  const needsAttentionCount = clusters.filter(
    (cluster) =>
      cluster.enabled &&
      (cluster.error || (cluster.clusterAgent && !cluster.connected))
  ).length
  const disabledCount = clusters.filter((cluster) => !cluster.enabled).length

  const isHealthy = (cluster: Cluster) =>
    cluster.enabled &&
    !cluster.error &&
    (!cluster.clusterAgent || cluster.connected)
  const visibleClusters = clusters.filter((cluster) => {
    const normalizedQuery = query.trim().toLowerCase()
    if (
      normalizedQuery &&
      !`${cluster.name} ${cluster.description ?? ''}`
        .toLowerCase()
        .includes(normalizedQuery)
    ) {
      return false
    }
    if (statusFilter === 'healthy' && !isHealthy(cluster)) return false
    if (
      statusFilter === 'attention' &&
      !(cluster.enabled && !isHealthy(cluster))
    )
      return false
    if (statusFilter === 'disabled' && cluster.enabled) return false
    if (agentFilter === 'agent' && !cluster.clusterAgent) return false
    if (agentFilter === 'direct' && cluster.clusterAgent) return false
    return true
  })
  const hasActiveFilters =
    query.trim() !== '' || statusFilter !== 'all' || agentFilter !== 'all'

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <IconServer className="h-5 w-5" />
                {t('clusterManagement.title', 'Cluster Management')}
              </CardTitle>
              <p className="text-muted-foreground mt-1 text-sm">
                {t(
                  'clusterManagement.subtitle',
                  'Connect clusters, check their health, and switch the workspace between them.'
                )}
              </p>
            </div>
            <div className="flex items-center gap-2">
              <div
                className="bg-muted/40 flex items-center rounded-md border p-0.5"
                role="group"
                aria-label={t('clusterManagement.view.label', 'View')}
              >
                <Button
                  type="button"
                  size="sm"
                  variant={view === 'cards' ? 'secondary' : 'ghost'}
                  className="h-7 px-2"
                  aria-pressed={view === 'cards'}
                  title={t('clusterManagement.view.cards', 'Card view')}
                  onClick={() => changeView('cards')}
                >
                  <IconLayoutGrid className="size-4" />
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant={view === 'table' ? 'secondary' : 'ghost'}
                  className="h-7 px-2"
                  aria-pressed={view === 'table'}
                  title={t('clusterManagement.view.table', 'Table view')}
                  onClick={() => changeView('table')}
                >
                  <IconList className="size-4" />
                </Button>
              </div>
              <Button
                variant="outline"
                onClick={() => {
                  importMutation.reset()
                  setShowImportDialog(true)
                }}
                className="gap-2"
              >
                <IconUpload className="size-4" />
                {t('clusterManagement.actions.import', 'Import Clusters')}
              </Button>
              <Button
                onClick={() => {
                  setEditingCluster(null)
                  setShowClusterDialog(true)
                }}
                className="gap-2"
              >
                <IconPlus className="h-4 w-4" />
                {t('clusterManagement.actions.add', 'Add Cluster')}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-5">
          <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
            <span className="text-muted-foreground">
              {t('clusterManagement.summary.total', 'Total')}{' '}
              <span className="text-foreground font-medium tabular-nums">
                {clusters.length}
              </span>
            </span>
            <span className="text-muted-foreground">
              {t('clusterManagement.health.connected', 'Connected')}{' '}
              <span className="text-foreground font-medium tabular-nums">
                {connectedCount}
              </span>
            </span>
            <span className="text-muted-foreground">
              {t('clusterManagement.summary.attention', 'Needs attention')}{' '}
              <span
                className={`font-medium tabular-nums ${
                  needsAttentionCount > 0 ? 'text-amber-600' : ''
                }`}
              >
                {needsAttentionCount}
              </span>
            </span>
            {disabledCount > 0 && (
              <span className="text-muted-foreground">
                {t('clusterManagement.health.disabled', 'Disabled')}{' '}
                <span className="text-foreground font-medium tabular-nums">
                  {disabledCount}
                </span>
              </span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder={t(
                'clusterManagement.filter.searchPlaceholder',
                'Search by name or description'
              )}
              className="h-8 w-full sm:w-64"
              aria-label={t(
                'clusterManagement.filter.searchLabel',
                'Search clusters'
              )}
            />
            <div
              className="bg-muted/40 flex items-center rounded-md border p-0.5"
              role="group"
              aria-label={t('clusterManagement.filter.status', 'Status filter')}
            >
              {(
                [
                  ['all', t('clusterManagement.filter.all', 'All')],
                  [
                    'healthy',
                    t('clusterManagement.health.connected', 'Healthy'),
                  ],
                  [
                    'attention',
                    t('clusterManagement.summary.attention', 'Needs attention'),
                  ],
                  [
                    'disabled',
                    t('clusterManagement.health.disabled', 'Disabled'),
                  ],
                ] as const
              ).map(([value, label]) => (
                <Button
                  key={value}
                  type="button"
                  size="sm"
                  variant={statusFilter === value ? 'secondary' : 'ghost'}
                  className="h-7 px-2 text-xs"
                  aria-pressed={statusFilter === value}
                  onClick={() => setStatusFilter(value)}
                >
                  {label}
                </Button>
              ))}
            </div>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-8 px-2 text-xs"
              aria-expanded={advancedOpen}
              onClick={() => setAdvancedOpen((prev) => !prev)}
            >
              {advancedOpen
                ? t('clusterManagement.filter.collapse', 'Hide filters')
                : t('clusterManagement.filter.expand', 'More filters')}
            </Button>
            {hasActiveFilters && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-8 px-2 text-xs"
                onClick={() => {
                  setQuery('')
                  setStatusFilter('all')
                  setAgentFilter('all')
                }}
              >
                {t('common.actions.reset', 'Reset')}
              </Button>
            )}
          </div>

          {advancedOpen && (
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="text-muted-foreground">
                {t('clusterManagement.filter.connection', 'Connection')}
              </span>
              {(
                [
                  ['all', t('clusterManagement.filter.all', 'All')],
                  ['agent', t('clusterManagement.type.agent', 'Cluster Agent')],
                  ['direct', t('clusterManagement.filter.direct', 'Direct')],
                ] as const
              ).map(([value, label]) => (
                <Button
                  key={value}
                  type="button"
                  size="sm"
                  variant={agentFilter === value ? 'secondary' : 'ghost'}
                  className="h-7 px-2 text-xs"
                  aria-pressed={agentFilter === value}
                  onClick={() => setAgentFilter(value)}
                >
                  {label}
                </Button>
              ))}
            </div>
          )}

          {clusters.length === 0 ? (
            <div className="text-muted-foreground py-12 text-center">
              <IconServer className="mx-auto mb-4 h-12 w-12 opacity-50" />
              <p>
                {t('clusterManagement.empty.title', 'No clusters configured')}
              </p>
              <p className="mt-1 text-sm">
                {t(
                  'clusterManagement.empty.description',
                  'Add your first cluster to get started'
                )}
              </p>
            </div>
          ) : visibleClusters.length === 0 ? (
            <div className="text-muted-foreground py-10 text-center text-sm">
              <p>
                {t(
                  'clusterManagement.filter.noMatch',
                  'No clusters match the current filters.'
                )}
              </p>
              <Button
                type="button"
                variant="link"
                size="sm"
                onClick={() => {
                  setQuery('')
                  setStatusFilter('all')
                  setAgentFilter('all')
                }}
              >
                {t('clusterManagement.filter.clear', 'Clear filters')}
              </Button>
            </div>
          ) : view === 'table' ? (
            <div className="overflow-hidden rounded-lg border">
              <ActionTable
                data={visibleClusters}
                columns={tableColumns}
                actions={rowActions}
              />
            </div>
          ) : (
            <div className="grid gap-3 sm:grid-cols-2 2xl:grid-cols-3">
              {visibleClusters.map((cluster) => (
                <ClusterCard
                  key={cluster.id}
                  cluster={cluster}
                  summary={overviewByName.get(cluster.name)}
                  isCurrent={currentCluster === cluster.name}
                  isSwitching={isSwitching ?? false}
                  onEnter={(target) => {
                    void setCurrentCluster(target.name)
                  }}
                  onEdit={(target) => {
                    setEditingCluster(target)
                    setShowClusterDialog(true)
                  }}
                  onRotateToken={(target) => rotateMutation.mutate(target.id)}
                  onRevokeToken={(target) => revokeMutation.mutate(target.id)}
                  onDelete={(target) => setDeletingCluster(target)}
                />
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Cluster Dialog (Add/Edit) */}
      <ClusterDialog
        open={showClusterDialog}
        onOpenChange={(open) => {
          setShowClusterDialog(open)
          if (!open) {
            setEditingCluster(null)
          }
        }}
        cluster={editingCluster}
        onSubmit={handleSubmitCluster}
      />

      <ClusterImportDialog
        open={showImportDialog}
        onOpenChange={(open) => {
          setShowImportDialog(open)
          if (!open) importMutation.reset()
        }}
        onSubmit={(config) => importMutation.mutate(config)}
        isSubmitting={importMutation.isPending}
        error={importMutation.error?.message}
      />

      <Dialog
        open={!!clusterAgentCommand}
        onOpenChange={(open) => {
          if (!open) {
            clusterAgentYamlRequestID.current += 1
            setClusterAgentCommand('')
            setClusterAgentYaml('')
            setClusterAgentYamlError(null)
            setIsClusterAgentYamlLoading(false)
            setClusterAgentManifestURL('')
            setClusterAgentCopyError(null)
          }
        }}
      >
        <DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="text-balance">
              {t(
                'clusterManagement.clusterAgent.title',
                'Connect Cluster Agent'
              )}
            </DialogTitle>
            <DialogDescription className="text-pretty">
              {t(
                'clusterManagement.clusterAgent.description',
                'Choose a command or Kubernetes YAML to run inside the target cluster. This connection information is shown only once.'
              )}
            </DialogDescription>
          </DialogHeader>
          <Tabs defaultValue="command">
            <TabsList className="grid w-full grid-cols-2">
              <TabsTrigger value="command">
                {t('clusterManagement.clusterAgent.command', 'Command')}
              </TabsTrigger>
              <TabsTrigger value="yaml">
                {t('clusterManagement.clusterAgent.yaml', 'Kubernetes YAML')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value="command" className="space-y-2">
              <div className="flex gap-2">
                <Input
                  readOnly
                  className="font-mono"
                  aria-label={t(
                    'clusterManagement.clusterAgent.command',
                    'Command'
                  )}
                  value={clusterAgentCommand}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label={t(
                    'clusterManagement.clusterAgent.copyCommand',
                    'Copy command'
                  )}
                  onClick={async () => {
                    if (!clusterAgentCommand) return
                    try {
                      await navigator.clipboard.writeText(clusterAgentCommand)
                      setClusterAgentCopyError(null)
                      toast.success(t('common.messages.copied', 'Copied'))
                    } catch {
                      setClusterAgentCopyError('command')
                    }
                  }}
                >
                  <IconCopy className="size-4" />
                </Button>
              </div>
              {clusterAgentCopyError === 'command' && (
                <p role="alert" className="text-sm text-destructive">
                  {t(
                    'clusterManagement.clusterAgent.copyError',
                    'Failed to copy. Copy the content manually.'
                  )}
                </p>
              )}
            </TabsContent>
            <TabsContent value="yaml" className="space-y-2">
              {clusterAgentManifestURL && (
                <div className="space-y-1">
                  <Label className="text-xs text-muted-foreground">
                    {t(
                      'clusterManagement.clusterAgent.applyUrl',
                      'Apply directly with URL'
                    )}
                  </Label>
                  <div className="flex gap-2">
                    <Input
                      readOnly
                      className="font-mono text-xs"
                      value={`kubectl apply -f "${clusterAgentManifestURL}"`}
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="icon"
                      aria-label={t(
                        'clusterManagement.clusterAgent.copyApplyCommand',
                        'Copy apply command'
                      )}
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(
                            `kubectl apply -f "${clusterAgentManifestURL}"`
                          )
                          setClusterAgentCopyError(null)
                          toast.success(t('common.messages.copied', 'Copied'))
                        } catch {
                          setClusterAgentCopyError('yaml')
                        }
                      }}
                    >
                      <IconCopy className="size-4" />
                    </Button>
                  </div>
                </div>
              )}
              <div className="space-y-1">
                <Label className="text-xs text-muted-foreground">
                  {t(
                    'clusterManagement.clusterAgent.orUseYaml',
                    'Or deploy with YAML'
                  )}
                </Label>
                {isClusterAgentYamlLoading ? (
                  <Skeleton className="h-96 w-full" />
                ) : clusterAgentYamlError ? (
                  <p role="alert" className="text-sm text-destructive">
                    {clusterAgentYamlError}
                  </p>
                ) : (
                  <Textarea
                    readOnly
                    className="h-96 resize-none font-mono text-xs"
                    aria-label={t(
                      'clusterManagement.clusterAgent.yaml',
                      'Kubernetes YAML'
                    )}
                    value={clusterAgentYaml}
                  />
                )}
              </div>
              {clusterAgentYaml && (
                <div className="flex justify-end">
                  <Button
                    type="button"
                    variant="outline"
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(clusterAgentYaml)
                        setClusterAgentCopyError(null)
                        toast.success(t('common.messages.copied', 'Copied'))
                      } catch {
                        setClusterAgentCopyError('yaml')
                      }
                    }}
                  >
                    <IconCopy className="size-4" />
                    {t('clusterManagement.clusterAgent.copyYaml', 'Copy YAML')}
                  </Button>
                </div>
              )}
              {clusterAgentCopyError === 'yaml' && (
                <p role="alert" className="text-sm text-destructive">
                  {t(
                    'clusterManagement.clusterAgent.copyError',
                    'Failed to copy. Copy the content manually.'
                  )}
                </p>
              )}
            </TabsContent>
          </Tabs>
          <DialogFooter>
            <Button
              type="button"
              onClick={() => {
                clusterAgentYamlRequestID.current += 1
                setClusterAgentCommand('')
                setClusterAgentYaml('')
                setClusterAgentYamlError(null)
                setIsClusterAgentYamlLoading(false)
                setClusterAgentManifestURL('')
                setClusterAgentCopyError(null)
              }}
            >
              {t('common.actions.close', 'Close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <DeleteConfirmationDialog
        open={!!deletingCluster}
        onOpenChange={() => setDeletingCluster(null)}
        onConfirm={handleDeleteCluster}
        resourceName={deletingCluster?.name || ''}
        resourceType="cluster"
        additionalNote={t(
          'clusterManagement.deleteConfirmation',
          "This action will only remove the current cluster's configuration in KubeOsprey and will not delete any cluster resources."
        )}
      />
    </div>
  )
}
