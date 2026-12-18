import { useMemo, useState } from 'react'
import {
  IconCircleCheckFilled,
  IconExclamationCircle,
} from '@tabler/icons-react'
import type { Container } from 'kubernetes-types/core/v1'
import { useTranslation } from 'react-i18next'

import {
  useHelmReleaseAutoUpgrade,
  useResource,
  useResourcesWatch,
} from '@/lib/api'
import { Button } from '@/components/ui/button'
import { HelmChartIcon } from '@/components/helm-chart-icon'
import { HelmReleaseHistoryTable } from '@/components/helmrelease/helmrelease-history'
import { HelmReleaseOverview } from '@/components/helmrelease/helmrelease-overview'
import { ResourcesTable } from '@/components/helmrelease/helmrelease-resources-table'
import { UpgradeHelmReleaseDialog } from '@/components/helmrelease/helmrelease-upgrade-dialog'
import { toManifestFiles } from '@/components/helmrelease/helmrelease-utils'
import { LogViewer } from '@/components/log-viewer'
import { ResourceYaml } from '@/components/resource-yaml'
import { YamlFileTreeViewerNative as YamlFileTreeViewer } from '@/components/yaml-file-tree-viewer-native'

import { HelmReleaseAutoUpgradeDialog } from './helmrelease-auto-upgrade-dialog'
import { ResourceDetailShell } from './resource-detail-shell'

export function HelmReleaseDetail(props: { namespace: string; name: string }) {
  const { namespace, name } = props
  const { t } = useTranslation()
  const [upgradeDialogOpen, setUpgradeDialogOpen] = useState(false)
  const [autoUpgradeDialogOpen, setAutoUpgradeDialogOpen] = useState(false)
  const { data, isLoading, error, refetch } = useResource(
    'helmrelease',
    name,
    namespace
  )
  const autoUpgradeQuery = useHelmReleaseAutoUpgrade(namespace, name, {
    enabled: !!data,
    staleTime: 30_000,
  })
  const isAutoUpgradeEnabled = autoUpgradeQuery.data?.enabled === true
  const autoUpgradeLastError = isAutoUpgradeEnabled
    ? autoUpgradeQuery.data?.lastError?.trim() || ''
    : ''
  const autoUpgradeButtonTitle = autoUpgradeLastError
    ? `${t('helm.actions.autoUpgrade')} (${t('common.fields.error')}: ${autoUpgradeLastError})`
    : isAutoUpgradeEnabled
      ? `${t('helm.actions.autoUpgrade')} (${t('status.enabled')})`
      : t('helm.actions.autoUpgrade')
  const releaseName = data?.spec?.releaseName || data?.metadata?.name
  const labelSelector = releaseName
    ? `app.kubernetes.io/instance=${releaseName}`
    : undefined
  const { data: releasePods, isLoading: isPodsLoading } = useResourcesWatch(
    'pods',
    namespace,
    {
      labelSelector,
      enabled: !!labelSelector,
    }
  )
  const containers = useMemo<Container[]>(() => {
    const seen = new Set<string>()
    const items: Container[] = []
    for (const pod of releasePods || []) {
      for (const container of pod.spec?.containers || []) {
        if (seen.has(container.name)) {
          continue
        }
        seen.add(container.name)
        items.push(container)
      }
    }
    return items
  }, [releasePods])
  const initContainers = useMemo<Container[]>(() => {
    const seen = new Set<string>()
    const items: Container[] = []
    for (const pod of releasePods || []) {
      for (const container of pod.spec?.initContainers || []) {
        if (seen.has(container.name)) {
          continue
        }
        seen.add(container.name)
        items.push(container)
      }
    }
    return items
  }, [releasePods])
  const manifestFiles = useMemo(
    () =>
      toManifestFiles(
        data?.spec?.manifest || '',
        data?.spec?.namespace || namespace,
        data?.status?.resources
      ),
    [
      data?.spec?.manifest,
      data?.spec?.namespace,
      data?.status?.resources,
      namespace,
    ]
  )

  return (
    <ResourceDetailShell
      resourceType="helmrelease"
      resourceLabel="Helm Release"
      name={name}
      namespace={namespace}
      data={data}
      isLoading={isLoading}
      error={error}
      onRefresh={refetch}
      showClone={false}
      titleIcon={
        data ? (
          <HelmChartIcon
            icon={data.spec?.icon}
            name={data.spec?.chartName || name}
            className="size-11"
          />
        ) : null
      }
      tabs={[
        {
          value: 'overview',
          label: t('common.tabs.overview'),
          content: data ? (
            <HelmReleaseOverview
              release={data}
              pods={releasePods}
              isPodsLoading={isPodsLoading}
            />
          ) : null,
        },
        {
          value: 'values',
          label: t('helm.tabs.values'),
          content: data ? (
            <ResourceYaml
              value={data.spec?.values || {}}
              title={t('helm.tabs.values')}
            />
          ) : null,
        },
        {
          value: 'resources',
          label: t('common.fields.resources'),
          content: <ResourcesTable resources={data?.status?.resources} />,
        },
        {
          value: 'history',
          label: t('common.tabs.history'),
          content: (
            <HelmReleaseHistoryTable
              namespace={namespace}
              name={name}
              currentRevision={data?.spec?.revision}
              onRollbackComplete={refetch}
            />
          ),
        },
        {
          value: 'logs',
          label: t('common.tabs.logs'),
          content: (
            <LogViewer
              namespace={namespace}
              pods={releasePods || []}
              containers={containers}
              initContainers={initContainers}
              labelSelector={labelSelector}
            />
          ),
        },
        {
          value: 'manifest',
          label: t('helm.tabs.manifest'),
          content: data ? (
            <YamlFileTreeViewer
              files={manifestFiles}
              title={t('helm.tabs.manifest')}
              emptyMessage={t('helm.messages.noResources')}
            />
          ) : null,
        },
      ]}
      showDescribe={false}
      showDelete
      headerActions={
        <>
          <Button
            variant="outline"
            size="sm"
            disabled={!data}
            title={autoUpgradeButtonTitle}
            aria-label={autoUpgradeButtonTitle}
            onClick={() => setAutoUpgradeDialogOpen(true)}
          >
            {autoUpgradeLastError ? (
              <IconExclamationCircle className="size-4 fill-red-500 dark:fill-red-400" />
            ) : isAutoUpgradeEnabled ? (
              <IconCircleCheckFilled className="size-4 fill-green-500 dark:fill-green-400" />
            ) : null}
            {t('helm.actions.autoUpgrade')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={!data}
            onClick={() => setUpgradeDialogOpen(true)}
          >
            {t('helm.actions.upgrade')}
          </Button>
          {data && upgradeDialogOpen ? (
            <UpgradeHelmReleaseDialog
              release={data}
              open={upgradeDialogOpen}
              onOpenChange={setUpgradeDialogOpen}
              onComplete={refetch}
            />
          ) : null}
          {data && autoUpgradeDialogOpen ? (
            <HelmReleaseAutoUpgradeDialog
              release={data}
              open={autoUpgradeDialogOpen}
              onOpenChange={setAutoUpgradeDialogOpen}
              onSaved={autoUpgradeQuery.refetch}
            />
          ) : null}
        </>
      }
    />
  )
}
