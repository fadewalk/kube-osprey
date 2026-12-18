import { useState } from 'react'
import { IconGitCompare } from '@tabler/icons-react'
import * as yaml from 'js-yaml'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import type { HelmReleaseHistoryItem } from '@/types/api'
import { rollbackHelmRelease, useHelmReleaseHistory } from '@/lib/api'
import { formatDate, translateError } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { HelmRevisionDiffDialog } from '@/components/helm-revision-diff-dialog'
import { SimpleTable } from '@/components/simple-table'
import { SimpleYamlEditor } from '@/components/simple-yaml-editor'

function HelmReleaseHistoryValuesDialog({
  item,
}: {
  item: HelmReleaseHistoryItem
}) {
  const { t } = useTranslation()
  const valuesYaml = yaml.dump(item.values || {}, { indent: 2 })

  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="w-24">
          {t('helm.tabs.values')}
        </Button>
      </DialogTrigger>
      <DialogContent className="flex h-[calc(100dvh-4rem)] w-[calc(100vw-4rem)] !max-w-4xl flex-col overflow-hidden sm:!max-w-4xl">
        <DialogHeader>
          <DialogTitle>{t('helmCharts.fields.customValues')}</DialogTitle>
          <DialogDescription>
            {t('common.fields.revision')} {item.revision}
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1">
          <SimpleYamlEditor
            value={valuesYaml}
            onChange={() => undefined}
            disabled
            height="calc(100dvh - 14rem)"
          />
        </div>
      </DialogContent>
    </Dialog>
  )
}

function HelmReleaseRollbackButton({
  item,
  namespace,
  name,
  disabled,
  onRollback,
}: {
  item: HelmReleaseHistoryItem
  namespace: string
  name: string
  disabled: boolean
  onRollback: (revision: number) => Promise<void>
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)

  const handleConfirm = async () => {
    await onRollback(item.revision)
    setOpen(false)
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button
          variant="outline"
          size="sm"
          className="w-24"
          disabled={disabled}
        >
          {t('helm.actions.rollback')}
        </Button>
      </DialogTrigger>
      <DialogContent className="!max-w-md sm:!max-w-md">
        <DialogHeader>
          <DialogTitle>{t('helm.messages.rollbackConfirmTitle')}</DialogTitle>
          <DialogDescription>
            {t('helm.messages.rollbackConfirmDescription', {
              namespace,
              name,
              revision: item.revision,
            })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => setOpen(false)}
            disabled={disabled}
          >
            {t('common.actions.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={() => void handleConfirm()}
            disabled={disabled}
          >
            {t('helm.actions.rollback')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function HelmReleaseHistoryTable({
  namespace,
  name,
  currentRevision,
  onRollbackComplete,
}: {
  namespace: string
  name: string
  currentRevision?: number
  onRollbackComplete: () => Promise<unknown>
}) {
  const { t } = useTranslation()
  const [rollingBackRevision, setRollingBackRevision] = useState<number | null>(
    null
  )
  const [diffPair, setDiffPair] = useState<{
    from: HelmReleaseHistoryItem
    to: HelmReleaseHistoryItem
  } | null>(null)
  const {
    data,
    isLoading,
    isError,
    error,
    refetch: refetchHistory,
  } = useHelmReleaseHistory(namespace, name)

  const handleRollback = async (revision: number) => {
    setRollingBackRevision(revision)
    try {
      await rollbackHelmRelease(namespace, name, revision)
      toast.success(t('helm.messages.rollbackStarted'))
      await Promise.all([refetchHistory(), onRollbackComplete()])
    } catch (err) {
      toast.error(translateError(err, t))
    } finally {
      setRollingBackRevision(null)
    }
  }

  const historyItems = data?.items || []
  const revisionLookup = new Map(
    historyItems.map((item) => [item.revision, item])
  )

  if (isLoading) {
    return (
      <Card>
        <CardContent className="pt-6 text-sm text-muted-foreground">
          {t('common.messages.loading')}
        </CardContent>
      </Card>
    )
  }

  if (isError) {
    return (
      <Card>
        <CardContent className="pt-6 text-sm text-destructive">
          {translateError(error, t)}
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('common.tabs.history')}</CardTitle>
      </CardHeader>
      <CardContent>
        <SimpleTable
          data={data?.items || []}
          emptyMessage={t('helm.messages.noHistory', 'No history found')}
          columns={[
            {
              header: t('common.fields.revision'),
              accessor: (item) => item.revision,
              cell: (value) => (
                <span className="font-medium tabular-nums">
                  {value as number}
                </span>
              ),
            },
            {
              header: t('common.fields.updated'),
              accessor: (item) => item,
              cell: (value) => {
                const item = value as HelmReleaseHistoryItem
                const timestamp =
                  item.lastDeployed || item.deleted || item.firstDeployed
                return (
                  <span className="text-sm text-muted-foreground">
                    {timestamp ? formatDate(timestamp) : '-'}
                  </span>
                )
              },
              align: 'left',
            },
            {
              header: t('common.fields.status'),
              accessor: (item) => item.status || '-',
              cell: (value) => value as string,
              align: 'left',
            },
            {
              header: t('helm.fields.chart'),
              accessor: (item) => item,
              cell: (value) => {
                const item = value as HelmReleaseHistoryItem
                return (
                  <div className="min-w-0">
                    <div className="truncate font-medium">
                      {item.chartName || item.chart || '-'}
                    </div>
                    <div className="truncate text-xs text-muted-foreground">
                      {item.chartVersion || '-'}
                    </div>
                  </div>
                )
              },
              align: 'left',
            },
            {
              header: t('helm.fields.appVersion'),
              accessor: (item) => item.appVersion || '-',
              cell: (value) => value as string,
              align: 'left',
            },
            {
              header: t('common.fields.description'),
              accessor: (item) => item.description || '-',
              cell: (value) => (
                <div className="max-w-md whitespace-pre-wrap break-words text-sm">
                  {value as string}
                </div>
              ),
              align: 'left',
            },
            {
              header: t('common.fields.actions'),
              accessor: (item) => item,
              cell: (value) => {
                const item = value as HelmReleaseHistoryItem
                const isCurrent = item.revision === currentRevision
                const previous = revisionLookup.get(item.revision - 1)
                return (
                  <div className="ml-auto grid w-max grid-cols-[2.5rem_6rem_6rem] items-center gap-2">
                    <Button
                      variant="ghost"
                      size="icon"
                      className="text-muted-foreground hover:text-foreground"
                      disabled={!previous}
                      title={t('helm.messages.diffWithPrevious', {
                        defaultValue: 'Diff values with previous revision',
                      })}
                      aria-label={t('helm.messages.diffWithPrevious', {
                        defaultValue: 'Diff values with previous revision',
                      })}
                      onClick={() =>
                        previous && setDiffPair({ from: previous, to: item })
                      }
                    >
                      <IconGitCompare className="h-4 w-4" />
                    </Button>
                    <HelmReleaseHistoryValuesDialog item={item} />
                    {isCurrent ? (
                      <Button
                        variant="outline"
                        size="sm"
                        className="w-24"
                        disabled
                      >
                        {t('common.fields.current')}
                      </Button>
                    ) : (
                      <HelmReleaseRollbackButton
                        item={item}
                        namespace={namespace}
                        name={name}
                        disabled={rollingBackRevision !== null}
                        onRollback={handleRollback}
                      />
                    )}
                  </div>
                )
              },
              align: 'right',
            },
          ]}
          pagination={{ enabled: true, pageSize: 10 }}
        />

        <HelmRevisionDiffDialog
          open={!!diffPair}
          onOpenChange={(open) => {
            if (!open) setDiffPair(null)
          }}
          from={diffPair?.from ?? null}
          to={diffPair?.to ?? null}
        />
      </CardContent>
    </Card>
  )
}
