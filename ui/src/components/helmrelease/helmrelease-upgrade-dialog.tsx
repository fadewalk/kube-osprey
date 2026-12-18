import { useMemo, useState, type FormEvent } from 'react'
import {
  isSameHelmVersion,
  useHelmReleaseChartSelection,
} from '@/pages/helmrelease-chart-selection'
import { HelmReleaseChartSelector } from '@/pages/helmrelease-chart-selector'
import * as yaml from 'js-yaml'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type {
  HelmChartVersion,
  HelmRelease,
  HelmReleaseDryRunResponse,
  HelmReleaseUpgradeRequest,
} from '@/types/api'
import {
  dryRunUpgradeHelmRelease,
  upgradeHelmRelease,
  useHelmChart,
  useHelmChartContent,
} from '@/lib/api'
import { formatDate, translateError } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { SimpleYamlEditor } from '@/components/simple-yaml-editor'
import { YamlFileTreeDiffViewerNative as YamlFileTreeDiffViewer } from '@/components/yaml-file-tree-viewer-native'

import { toDryRunDiffFiles } from './helmrelease-utils'

export function UpgradeHelmReleaseDialog({
  release,
  open,
  onOpenChange,
  onComplete,
}: {
  release: HelmRelease
  open: boolean
  onOpenChange: (open: boolean) => void
  onComplete: () => Promise<unknown>
}) {
  const { t } = useTranslation()
  const chartName = release.spec?.chartName || release.spec?.chart || ''
  const currentVersion = release.spec?.chartVersion || ''
  const [selectedRepository, setSelectedRepository] = useState('')
  const [selectedVersion, setSelectedVersion] = useState('')
  const [valuesYaml, setValuesYaml] = useState(() =>
    yaml.dump(release.spec?.values || {}, { indent: 2 })
  )
  const [forceConflicts, setForceConflicts] = useState(false)
  const [wait, setWait] = useState(false)
  const [rollbackOnFailure, setRollbackOnFailure] = useState(false)
  const [ignoreMetadataChanges, setIgnoreMetadataChanges] = useState(false)
  const releaseDefaultValues = useMemo(
    () => yaml.dump(release.spec?.defaultValues || {}, { indent: 2 }),
    [release.spec?.defaultValues]
  )
  const [error, setError] = useState('')
  const [isUpgrading, setIsUpgrading] = useState(false)
  const [isDryRunning, setIsDryRunning] = useState(false)
  const [dryRunPreview, setDryRunPreview] =
    useState<HelmReleaseDryRunResponse | null>(null)
  const chartSelection = useHelmReleaseChartSelection({
    chartName,
    currentVersion,
    open: open && !!chartName,
    selectedRepository,
  })
  const {
    activeChart,
    activeChartSource,
    activeRepository,
    currentVersionChart,
  } = chartSelection
  const latestChartQuery = useHelmChart(
    activeRepository || undefined,
    chartName,
    undefined,
    activeChartSource
  )
  const currentVersionOption = latestChartQuery.data?.versions?.find(
    (version) => isSameHelmVersion(version.version, currentVersion)
  )
  const activeVersion =
    selectedVersion ||
    currentVersionChart?.version ||
    currentVersionOption?.version ||
    currentVersion ||
    latestChartQuery.data?.version ||
    activeChart?.version ||
    ''
  const selectedChartQuery = useHelmChart(
    activeRepository || undefined,
    chartName,
    activeVersion || undefined,
    activeChartSource
  )
  const defaultValuesQuery = useHelmChartContent(
    activeRepository || undefined,
    chartName,
    'values',
    activeVersion || undefined,
    activeChartSource,
    open && !!activeChart && !!activeVersion
  )
  const versionOptions = useMemo<HelmChartVersion[]>(() => {
    if (latestChartQuery.data?.versions?.length) {
      return latestChartQuery.data.versions
    }
    if (activeVersion) {
      return [{ version: activeVersion }]
    }
    return []
  }, [activeVersion, latestChartQuery.data?.versions])
  const visibleVersionOptions = useMemo<HelmChartVersion[]>(() => {
    if (
      !activeVersion ||
      versionOptions.some((version) =>
        isSameHelmVersion(version.version, activeVersion)
      )
    ) {
      return versionOptions
    }
    return [{ version: activeVersion }, ...versionOptions]
  }, [activeVersion, versionOptions])
  const chartUrl = selectedChartQuery.data?.chartUrl
  const isVersionLoading = !!activeChart && latestChartQuery.isLoading
  const isChartPackageLoading = !!activeChart && selectedChartQuery.isLoading
  const isDefaultValuesLoading = defaultValuesQuery.isLoading
  const readableError = error.replace(/\s&&\s/g, '\n')
  const defaultValues = isDefaultValuesLoading
    ? t('helm.messages.loadingValues', {
        defaultValue: 'Loading values...',
      })
    : defaultValuesQuery.data?.content || releaseDefaultValues
  const dryRunDiffFiles = useMemo(
    () =>
      dryRunPreview
        ? toDryRunDiffFiles(dryRunPreview.resources, {
            ignoreMetadataChanges,
          })
        : [],
    [dryRunPreview, ignoreMetadataChanges]
  )

  const buildUpgradeRequest = (): HelmReleaseUpgradeRequest | null => {
    setError('')

    if (!chartUrl) {
      setError(t('helmCharts.messages.noChartUrl'))
      return null
    }

    let values: Record<string, unknown> = {}
    if (valuesYaml.trim()) {
      try {
        const parsed = yaml.load(valuesYaml)
        if (parsed && (typeof parsed !== 'object' || Array.isArray(parsed))) {
          setError(t('helmCharts.messages.invalidValues'))
          return null
        }
        values = (parsed || {}) as Record<string, unknown>
      } catch (err) {
        setError(translateError(err, t))
        return null
      }
    }

    return {
      chartUrl,
      repositoryName: activeChart?.repositoryName,
      source: activeChart?.source,
      values,
      forceConflicts,
      wait,
      rollbackOnFailure,
    }
  }

  const handleDryRun = async () => {
    const request = buildUpgradeRequest()
    if (!request) {
      return
    }

    setIsDryRunning(true)
    try {
      const preview = await dryRunUpgradeHelmRelease(
        release.metadata.namespace,
        release.metadata.name,
        request
      )
      setDryRunPreview(preview)
    } catch (err) {
      const message = translateError(err, t)
      setError(message)
    } finally {
      setIsDryRunning(false)
    }
  }

  const handleUpgrade = async () => {
    const request = buildUpgradeRequest()
    if (!request) {
      return
    }

    setIsUpgrading(true)
    try {
      await upgradeHelmRelease(
        release.metadata.namespace,
        release.metadata.name,
        request
      )
      onOpenChange(false)
      await onComplete()
    } catch (err) {
      const message = translateError(err, t)
      setError(message)
    } finally {
      setIsUpgrading(false)
    }
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (dryRunPreview) {
      await handleUpgrade()
      return
    }
    await handleDryRun()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="flex h-[calc(100dvh-4rem)] max-h-[calc(100dvh-4rem)] w-[calc(100vw-4rem)] !max-w-[calc(100vw-4rem)] flex-col overflow-hidden"
        onPointerDownOutside={(event) => {
          event.preventDefault()
        }}
        onEscapeKeyDown={(event) => {
          event.preventDefault()
        }}
      >
        <form
          onSubmit={handleSubmit}
          className="flex h-full min-h-0 flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>{t('helm.actions.upgrade')}</DialogTitle>
            <DialogDescription>
              {release.metadata.namespace}/{release.metadata.name}
            </DialogDescription>
          </DialogHeader>

          {error ? (
            <div
              role="alert"
              className="max-h-40 overflow-y-auto rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm leading-5"
            >
              <div className="mb-1 font-medium text-destructive">
                {t('common.fields.errorDetails')}
              </div>
              <pre className="m-0 whitespace-pre-wrap break-words font-mono text-xs leading-5 text-foreground">
                {readableError}
              </pre>
            </div>
          ) : null}

          <div
            className={
              dryRunPreview
                ? 'flex min-h-0 flex-1 flex-col gap-4 overflow-hidden pr-1'
                : 'min-h-0 flex-1 space-y-4 overflow-y-auto pr-1'
            }
          >
            <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_14rem]">
              <HelmReleaseChartSelector
                selection={chartSelection}
                disabled={isUpgrading || isDryRunning || !!dryRunPreview}
                detailVersion={activeVersion}
                className="md:max-w-xl"
                onSelectedRepositoryChange={(value) => {
                  setSelectedRepository(value)
                  setSelectedVersion('')
                  setDryRunPreview(null)
                }}
              />

              <div className="grid gap-2">
                <Label>{t('helm.fields.version')}</Label>
                {visibleVersionOptions.length > 0 ? (
                  <Select
                    value={activeVersion}
                    onValueChange={(value) => {
                      setSelectedVersion(value)
                      setDryRunPreview(null)
                    }}
                    disabled={isUpgrading || isDryRunning || !!dryRunPreview}
                  >
                    <SelectTrigger className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent
                      className="min-w-80"
                      viewportClassName="h-auto max-h-72 overflow-y-auto"
                    >
                      {visibleVersionOptions.map((version) => (
                        <SelectItem
                          key={version.version}
                          value={version.version}
                          textValue={version.version}
                        >
                          <span className="tabular-nums">
                            {version.version}
                          </span>
                          {isSameHelmVersion(
                            version.version,
                            currentVersion
                          ) ? (
                            <span className="text-xs text-muted-foreground">
                              {t('common.fields.current')}
                            </span>
                          ) : null}
                          {version.appVersion ? (
                            <span className="text-xs text-muted-foreground">
                              {version.appVersion}
                            </span>
                          ) : null}
                          {version.publishedAt ? (
                            <span className="text-xs text-muted-foreground tabular-nums">
                              {formatDate(version.publishedAt)}
                            </span>
                          ) : null}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                ) : (
                  <div className="flex h-9 items-center rounded-md border bg-muted/30 px-3 text-sm text-muted-foreground">
                    {isVersionLoading ? (
                      <>
                        <Loader2 className="mr-2 size-4 animate-spin" />
                        {t('helm.messages.loadingVersions', {
                          defaultValue: 'Loading versions...',
                        })}
                      </>
                    ) : (
                      '-'
                    )}
                  </div>
                )}
                {isVersionLoading ? (
                  <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                    <Loader2 className="size-3 animate-spin" />
                    {t('helm.messages.loadingVersions', {
                      defaultValue: 'Loading versions...',
                    })}
                  </p>
                ) : null}
                {isChartPackageLoading ? (
                  <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                    <Loader2 className="size-3 animate-spin" />
                    {t('helm.messages.loadingChartPackage', {
                      defaultValue: 'Loading chart package...',
                    })}
                  </p>
                ) : null}
              </div>
            </div>

            {dryRunPreview ? (
              <div className="flex min-h-0 flex-1 flex-col gap-2">
                <div className="flex flex-wrap items-center justify-end gap-3 text-sm">
                  <Label
                    htmlFor="helm-dry-run-ignore-metadata-changes"
                    className="flex items-center gap-2 font-normal text-muted-foreground"
                  >
                    <Checkbox
                      id="helm-dry-run-ignore-metadata-changes"
                      checked={ignoreMetadataChanges}
                      onCheckedChange={(value) =>
                        setIgnoreMetadataChanges(value === true)
                      }
                      disabled={isUpgrading || isDryRunning}
                    />
                    {t('helm.fields.ignoreLabelsAnnotationsChanges')}
                  </Label>
                </div>
                <YamlFileTreeDiffViewer
                  files={dryRunDiffFiles}
                  title={t('helm.fields.dryRunPreview')}
                  emptyMessage={t('helm.messages.noDryRunResources')}
                  fillHeight
                />
              </div>
            ) : (
              <div className="grid min-h-0 gap-4 lg:grid-cols-2">
                <div className="grid min-h-0 gap-2">
                  <div className="flex items-center justify-between gap-2">
                    <Label>{t('helmCharts.fields.defaultValues')}</Label>
                    {isDefaultValuesLoading ? (
                      <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                        <Loader2 className="size-3 animate-spin" />
                        {t('helm.messages.loadingValues', {
                          defaultValue: 'Loading values...',
                        })}
                      </span>
                    ) : null}
                  </div>
                  <SimpleYamlEditor
                    value={defaultValues}
                    onChange={() => undefined}
                    disabled
                    height="calc(100dvh - 20rem)"
                  />
                </div>

                <div className="grid min-h-0 gap-2">
                  <Label>{t('helmCharts.fields.customValues')}</Label>
                  <SimpleYamlEditor
                    value={valuesYaml}
                    onChange={(value) => {
                      setValuesYaml(value || '')
                      setDryRunPreview(null)
                    }}
                    disabled={isUpgrading || isDryRunning}
                    height="calc(100dvh - 20rem)"
                  />
                </div>
              </div>
            )}

            {defaultValuesQuery.error ? (
              <p className="text-sm text-destructive">
                {translateError(defaultValuesQuery.error, t)}
              </p>
            ) : null}
          </div>

          <DialogFooter className="items-center gap-3">
            <div className="flex flex-wrap items-center justify-end gap-3 text-sm">
              <Label
                htmlFor="helm-upgrade-force-conflicts"
                className="flex items-center gap-2 font-normal text-muted-foreground"
              >
                <Checkbox
                  id="helm-upgrade-force-conflicts"
                  checked={forceConflicts}
                  onCheckedChange={(value) => setForceConflicts(value === true)}
                  disabled={isUpgrading || isDryRunning}
                />
                {t('helm.fields.forceConflicts')}
              </Label>
              <Label
                htmlFor="helm-upgrade-wait"
                className="flex items-center gap-2 font-normal text-muted-foreground"
              >
                <Checkbox
                  id="helm-upgrade-wait"
                  checked={wait}
                  onCheckedChange={(value) => setWait(value === true)}
                  disabled={isUpgrading || isDryRunning}
                />
                {t('helm.fields.wait')}
              </Label>
              <Label
                htmlFor="helm-upgrade-rollback-on-failure"
                className="flex items-center gap-2 font-normal text-muted-foreground"
              >
                <Checkbox
                  id="helm-upgrade-rollback-on-failure"
                  checked={rollbackOnFailure}
                  onCheckedChange={(value) =>
                    setRollbackOnFailure(value === true)
                  }
                  disabled={isUpgrading || isDryRunning}
                />
                {t('helm.fields.rollbackOnFailure')}
              </Label>
            </div>
            {dryRunPreview ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => setDryRunPreview(null)}
                disabled={isUpgrading || isDryRunning}
              >
                {t('helm.actions.backToValues')}
              </Button>
            ) : (
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
                disabled={isUpgrading || isDryRunning}
              >
                {t('common.actions.cancel')}
              </Button>
            )}
            {!dryRunPreview ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => void handleDryRun()}
                disabled={
                  isUpgrading ||
                  isDryRunning ||
                  !activeVersion ||
                  isChartPackageLoading ||
                  !chartUrl
                }
              >
                {isDryRunning ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : null}
                {t('helm.actions.dryRun')}
              </Button>
            ) : null}
            <Button
              type="button"
              onClick={() => void handleUpgrade()}
              disabled={
                isUpgrading ||
                isDryRunning ||
                !activeVersion ||
                isChartPackageLoading ||
                !chartUrl
              }
            >
              {isUpgrading ? <Loader2 className="size-4 animate-spin" /> : null}
              {t('helm.actions.upgrade')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
