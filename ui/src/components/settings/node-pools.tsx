import { useMemo, useState } from 'react'
import {
  IconBox,
  IconCheck,
  IconCpu,
  IconPlus,
  IconRefresh,
  IconTrash,
  IconX,
} from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  createNodePool,
  deleteNodePool,
  fetchNodePoolCandidates,
  fetchNodePools,
  type NodePool,
} from '@/lib/api/governance'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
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

const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function NodePoolsSettings() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)
  const [poolName, setPoolName] = useState('')
  const [selectedNodes, setSelectedNodes] = useState<string[]>([])
  const [pendingDelete, setPendingDelete] = useState<string | null>(null)

  const poolsQuery = useQuery({
    queryKey: ['node-pools'],
    queryFn: fetchNodePools,
    refetchInterval: 30000,
  })

  const candidatesQuery = useQuery({
    queryKey: ['node-pool-candidates'],
    queryFn: fetchNodePoolCandidates,
    enabled: createOpen,
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['node-pools'] })
    void queryClient.invalidateQueries({ queryKey: ['node-pool-candidates'] })
  }

  const createMutation = useMutation({
    mutationFn: () => createNodePool(poolName.trim(), selectedNodes),
    onSuccess: (result) => {
      toast.success(
        t('settings.nodePools.create.success')
          .replace('{{name}}', result.name)
          .replace('{{count}}', String(result.nodes.length))
      )
      setCreateOpen(false)
      setPoolName('')
      setSelectedNodes([])
      invalidate()
    },
    onError: (error: Error) => toast.error(error.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => deleteNodePool(name),
    onSuccess: (result) => {
      toast.success(
        t('settings.nodePools.delete.success').replace('{{name}}', result.name)
      )
      setPendingDelete(null)
      invalidate()
    },
    onError: (error: Error) => toast.error(error.message),
  })

  const nameError = useMemo(() => {
    const trimmed = poolName.trim()
    if (!trimmed) return null
    if (trimmed === '__unassigned__') {
      return t('settings.nodePools.create.reservedName')
    }
    if (trimmed.length > 63) return t('settings.nodePools.create.nameTooLong')
    if (!NAME_PATTERN.test(trimmed)) {
      return t('settings.nodePools.create.nameInvalid')
    }
    const exists = poolsQuery.data?.pools.some((pool) => pool.name === trimmed)
    if (exists) return t('settings.nodePools.create.nameTaken')
    return null
  }, [poolName, poolsQuery.data, t])

  const toggleNode = (name: string) => {
    setSelectedNodes((prev) =>
      prev.includes(name)
        ? prev.filter((item) => item !== name)
        : [...prev, name]
    )
  }

  const pools = poolsQuery.data?.pools ?? []
  const assigned = pools.filter((pool) => !pool.unassigned)
  const unassigned = pools.find((pool) => pool.unassigned)

  const renderPool = (pool: NodePool) => (
    <Card key={pool.name} className={cn(pool.unassigned && 'border-dashed')}>
      <CardHeader className="flex flex-row items-start justify-between gap-3 space-y-0">
        <div>
          <CardTitle className="flex items-center gap-2 text-base">
            {pool.unassigned ? (
              <IconBox className="size-4 text-muted-foreground" />
            ) : (
              <IconCpu className="size-4 text-muted-foreground" />
            )}
            {pool.unassigned
              ? t('settings.nodePools.unassignedTitle')
              : pool.name}
            {!pool.unassigned && (
              <Badge variant="outline" className="font-mono text-[11px]">
                {t('settings.nodePools.nodeCount')
                  .replace('{{ready}}', String(pool.readyCount))
                  .replace('{{total}}', String(pool.nodeCount))}
              </Badge>
            )}
          </CardTitle>
          <p className="mt-1 text-xs text-muted-foreground">
            {pool.unassigned
              ? t('settings.nodePools.unassignedDescription')
              : t('settings.nodePools.poolMeta')
                  .replace('{{cpu}}', pool.cpu)
                  .replace('{{memory}}', pool.memory)
                  .replace('{{pods}}', pool.podCapacity)}
          </p>
        </div>
        {!pool.unassigned && (
          <Button
            variant="ghost"
            size="sm"
            className="text-destructive hover:text-destructive"
            onClick={() => setPendingDelete(pool.name)}
          >
            <IconTrash className="size-4" />
            {t('common.actions.delete')}
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {pool.nodes.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('settings.nodePools.emptyPool')}
          </p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {pool.nodes.map((node) => (
              <span
                key={node.name}
                className="inline-flex items-center gap-1.5 rounded-md border bg-card px-2 py-1 text-xs"
                title={`${node.internalAddress} · ${node.kubeletVersion}`}
              >
                {node.ready ? (
                  <IconCheck className="size-3 text-emerald-500" />
                ) : (
                  <IconX className="size-3 text-destructive" />
                )}
                <span className="font-medium">{node.name}</span>
                <span className="text-muted-foreground">
                  {node.roles.join(',')}
                </span>
                {!node.schedulable && (
                  <span className="text-amber-600">
                    {t('settings.nodePools.cordoned')}
                  </span>
                )}
              </span>
            ))}
          </div>
        )}
        {pool.versions.length > 0 && (
          <p className="text-xs text-muted-foreground">
            {t('settings.nodePools.versions')}: {pool.versions.join(' / ')}
          </p>
        )}
      </CardContent>
    </Card>
  )

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold">
            {t('settings.nodePools.title')}
          </h2>
          <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
            {t('settings.nodePools.description')}
          </p>
          <p className="mt-1 font-mono text-xs text-muted-foreground">
            {t('settings.nodePools.labelKey')}: kube-osprey.io/node-pool
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => void poolsQuery.refetch()}
          >
            <IconRefresh
              className={cn('size-4', poolsQuery.isFetching && 'animate-spin')}
            />
            {t('common.actions.refresh')}
          </Button>
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <IconPlus className="size-4" />
            {t('settings.nodePools.createAction')}
          </Button>
        </div>
      </div>

      {poolsQuery.isLoading ? (
        <div className="space-y-4">
          <Skeleton className="h-32 w-full" />
          <Skeleton className="h-32 w-full" />
        </div>
      ) : assigned.length === 0 && !unassigned ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-2 py-14 text-center">
            <IconCpu className="size-8 text-muted-foreground/60" />
            <p className="text-sm font-medium">
              {t('settings.nodePools.empty.title')}
            </p>
            <p className="max-w-md text-xs text-muted-foreground">
              {t('settings.nodePools.empty.hint')}
            </p>
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-4">
          {assigned.map(renderPool)}
          {unassigned && renderPool(unassigned)}
        </div>
      )}

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('settings.nodePools.create.title')}</DialogTitle>
            <DialogDescription>
              {t('settings.nodePools.create.description')}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="pool-name">
                {t('settings.nodePools.create.nameLabel')}
              </Label>
              <Input
                id="pool-name"
                value={poolName}
                onChange={(event) => setPoolName(event.target.value)}
                placeholder="gpu-a100"
                className="font-mono"
                autoComplete="off"
                spellCheck={false}
              />
              {nameError ? (
                <p className="text-xs text-destructive">{nameError}</p>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {t('settings.nodePools.create.nameHint')}
                </p>
              )}
            </div>

            <div className="space-y-1.5">
              <Label>{t('settings.nodePools.create.nodesLabel')}</Label>
              <div className="max-h-64 space-y-1 overflow-y-auto rounded-md border p-2">
                {candidatesQuery.isLoading && (
                  <p className="px-1 py-2 text-xs text-muted-foreground">
                    {t('settings.nodePools.create.loadingNodes')}
                  </p>
                )}
                {candidatesQuery.data?.nodes.length === 0 && (
                  <p className="px-1 py-2 text-xs text-muted-foreground">
                    {t('settings.nodePools.create.noNodes')}
                  </p>
                )}
                {candidatesQuery.data?.nodes.map((node) => (
                  <label
                    key={node.name}
                    className="flex cursor-pointer items-center gap-2 rounded px-1 py-1.5 text-sm hover:bg-accent"
                  >
                    <Checkbox
                      checked={selectedNodes.includes(node.name)}
                      onCheckedChange={() => toggleNode(node.name)}
                    />
                    <span className="font-medium">{node.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {node.roles.join(',')}
                    </span>
                    {node.pool && (
                      <Badge
                        variant="secondary"
                        className="ml-auto text-[10px]"
                      >
                        {node.pool}
                      </Badge>
                    )}
                  </label>
                ))}
              </div>
              <p className="text-xs text-muted-foreground">
                {t('settings.nodePools.create.selected')
                  .replace('{{count}}', String(selectedNodes.length))
                  .replace(
                    '{{total}}',
                    String(candidatesQuery.data?.nodes.length ?? 0)
                  )}
              </p>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              disabled={
                createMutation.isPending ||
                Boolean(nameError) ||
                !poolName.trim() ||
                selectedNodes.length === 0
              }
              onClick={() => createMutation.mutate()}
            >
              {createMutation.isPending
                ? t('settings.nodePools.create.submitting')
                : t('settings.nodePools.create.submit')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={pendingDelete !== null}
        onOpenChange={(open) => !open && setPendingDelete(null)}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('settings.nodePools.delete.title')}</DialogTitle>
            <DialogDescription>
              {t('settings.nodePools.delete.description').replace(
                '{{name}}',
                pendingDelete ?? ''
              )}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setPendingDelete(null)}>
              {t('common.actions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={deleteMutation.isPending}
              onClick={() =>
                pendingDelete && deleteMutation.mutate(pendingDelete)
              }
            >
              {deleteMutation.isPending
                ? t('settings.nodePools.delete.deleting')
                : t('settings.nodePools.delete.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
