import { useCallback, useRef, useState } from 'react'
import { IconCopy, IconPlus, IconServer, IconUpload } from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Cluster } from '@/types/api'
import {
  ClusterCreateRequest,
  ClusterUpdateRequest,
  createCluster,
  deleteCluster,
  importClusters,
  revokeClusterAgentToken,
  rotateClusterAgentToken,
  updateCluster,
  useClusterList,
} from '@/lib/api'
import { useCluster } from '@/hooks/use-cluster'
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
import { DeleteConfirmationDialog } from '@/components/delete-confirmation-dialog'

import { ClusterCard } from './cluster-card'
import { ClusterDialog } from './cluster-dialog'
import { ClusterImportDialog } from './cluster-import-dialog'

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
          ) : (
            <div className="grid gap-3 sm:grid-cols-2 2xl:grid-cols-3">
              {clusters.map((cluster) => (
                <ClusterCard
                  key={cluster.id}
                  cluster={cluster}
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
