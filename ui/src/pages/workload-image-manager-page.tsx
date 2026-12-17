import { useMemo, useState } from 'react'
import {
  IconArrowsExchange,
  IconBox,
  IconInfoCircle,
  IconRefresh,
  IconSearch,
  IconStack2,
} from '@tabler/icons-react'
import type {
  DaemonSet,
  Deployment,
  StatefulSet,
} from 'kubernetes-types/apps/v1'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'

import { useResources } from '@/lib/api'
import { updateWorkloadImage } from '@/lib/api/workload-ops'
import { imageRepo, imageTag } from '@/lib/image-ref'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NamespaceSelector } from '@/components/selector/namespace-selector'

type WorkloadKind = 'deployments' | 'statefulsets' | 'daemonsets'

const ALL_KINDS: WorkloadKind[] = ['deployments', 'statefulsets', 'daemonsets']

const KIND_LABEL: Record<WorkloadKind, string> = {
  deployments: 'Deployment',
  statefulsets: 'StatefulSet',
  daemonsets: 'DaemonSet',
}

interface ImageRow {
  key: string
  kind: WorkloadKind
  name: string
  namespace: string
  replicas: number
  container: string
  image: string
}

type WorkloadLike = Deployment | StatefulSet | DaemonSet

function toRows(kind: WorkloadKind, items: WorkloadLike[]): ImageRow[] {
  const rows: ImageRow[] = []
  for (const item of items) {
    const name = item.metadata?.name ?? ''
    const namespace = item.metadata?.namespace ?? ''
    if (!name) continue
    const containers = item.spec?.template?.spec?.containers ?? []
    const replicas =
      (item as Deployment).spec?.replicas ??
      (item as StatefulSet).spec?.replicas ??
      1
    for (const container of containers) {
      const image = container.image ?? ''
      rows.push({
        key: `${kind}/${namespace}/${name}/${container.name}`,
        kind,
        name,
        namespace,
        replicas,
        container: container.name,
        image,
      })
    }
  }
  return rows
}

export function WorkloadImageManagerPage() {
  const { t } = useTranslation()
  const [activeKinds, setActiveKinds] = useState<WorkloadKind[]>(ALL_KINDS)
  const [namespace, setNamespace] = useState<string>('_all')
  const [keyword, setKeyword] = useState('')
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [fromTag, setFromTag] = useState('')
  const [toTag, setToTag] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const deployments = useResources('deployments', undefined, {
    refreshInterval: 30000,
  })
  const statefulsets = useResources('statefulsets', undefined, {
    refreshInterval: 30000,
  })
  const daemonsets = useResources('daemonsets', undefined, {
    refreshInterval: 30000,
  })

  const loading =
    deployments.isLoading || statefulsets.isLoading || daemonsets.isLoading

  const allRows = useMemo(() => {
    const rows: ImageRow[] = []
    if (activeKinds.includes('deployments')) {
      rows.push(...toRows('deployments', deployments.data ?? []))
    }
    if (activeKinds.includes('statefulsets')) {
      rows.push(...toRows('statefulsets', statefulsets.data ?? []))
    }
    if (activeKinds.includes('daemonsets')) {
      rows.push(...toRows('daemonsets', daemonsets.data ?? []))
    }
    return rows
  }, [activeKinds, deployments.data, statefulsets.data, daemonsets.data])

  const filteredRows = useMemo(() => {
    const needle = keyword.trim().toLowerCase()
    return allRows.filter((row) => {
      if (namespace !== '_all' && row.namespace !== namespace) return false
      if (!needle) return true
      return (
        row.name.toLowerCase().includes(needle) ||
        row.namespace.toLowerCase().includes(needle) ||
        row.container.toLowerCase().includes(needle) ||
        row.image.toLowerCase().includes(needle)
      )
    })
  }, [allRows, keyword, namespace])

  const pendingChanges = useMemo(
    () =>
      filteredRows.filter((row) => {
        const draft = drafts[row.key]?.trim()
        return Boolean(draft) && draft !== row.image
      }),
    [drafts, filteredRows]
  )

  const workloadCount = useMemo(
    () =>
      new Set(
        filteredRows.map((row) => `${row.kind}/${row.namespace}/${row.name}`)
      ).size,
    [filteredRows]
  )

  const toggleKind = (kind: WorkloadKind) => {
    setActiveKinds((prev) => {
      if (prev.includes(kind)) {
        const next = prev.filter((item) => item !== kind)
        return next.length === 0 ? prev : next
      }
      return [...prev, kind]
    })
  }

  const applyTagReplacement = () => {
    const from = fromTag.trim()
    const to = toTag.trim()
    if (!from || !to) {
      toast.error(t('workloadImages.replacement.incomplete'))
      return
    }
    let affected = 0
    setDrafts((prev) => {
      const next = { ...prev }
      for (const row of filteredRows) {
        if (imageTag(row.image) !== from) continue
        next[row.key] = `${imageRepo(row.image)}:${to}`
        affected += 1
      }
      return next
    })
    if (affected === 0) {
      toast.info(t('workloadImages.replacement.noMatch', { tag: from }))
    } else {
      toast.success(
        t('workloadImages.replacement.applied', { count: affected, tag: to })
      )
    }
  }

  const resetDrafts = () => setDrafts({})

  const submitChanges = async () => {
    if (pendingChanges.length === 0) return
    setSubmitting(true)
    let ok = 0
    const failures: string[] = []
    for (const row of pendingChanges) {
      try {
        await updateWorkloadImage({
          kind: row.kind,
          namespace: row.namespace,
          name: row.name,
          container: row.container,
          image: drafts[row.key].trim(),
        })
        ok += 1
      } catch (error) {
        failures.push(
          `${row.namespace}/${row.name} · ${row.container}: ${
            error instanceof Error ? error.message : String(error)
          }`
        )
      }
    }
    setSubmitting(false)
    if (ok > 0) {
      toast.success(t('workloadImages.submit.success', { count: ok }))
      setDrafts((prev) => {
        const next = { ...prev }
        for (const row of pendingChanges) delete next[row.key]
        return next
      })
      void deployments.refetch()
      void statefulsets.refetch()
      void daemonsets.refetch()
    }
    if (failures.length > 0) {
      toast.error(
        t('workloadImages.submit.partialFailure', {
          count: failures.length,
          first: failures[0],
        })
      )
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
            <IconArrowsExchange className="size-6 text-muted-foreground" />
            {t('workloadImages.title')}
          </h1>
          <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
            {t('workloadImages.description')}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              void deployments.refetch()
              void statefulsets.refetch()
              void daemonsets.refetch()
            }}
          >
            <IconRefresh className={cn('size-4', loading && 'animate-spin')} />
            {t('common.actions.refresh')}
          </Button>
          <Button
            size="sm"
            disabled={submitting || pendingChanges.length === 0}
            onClick={() => void submitChanges()}
          >
            {submitting
              ? t('workloadImages.submit.running')
              : t('workloadImages.submit.action', {
                  count: pendingChanges.length,
                })}
          </Button>
        </div>
      </div>

      <div className="rounded-lg border bg-card">
        <div className="flex flex-wrap items-center gap-3 border-b p-3">
          <div className="flex items-center gap-1">
            {ALL_KINDS.map((kind) => (
              <button
                key={kind}
                type="button"
                onClick={() => toggleKind(kind)}
                className={cn(
                  'rounded-md border px-2.5 py-1 text-xs font-medium transition-colors',
                  activeKinds.includes(kind)
                    ? 'border-primary/40 bg-primary/10 text-primary'
                    : 'border-transparent bg-muted text-muted-foreground hover:bg-accent'
                )}
              >
                {KIND_LABEL[kind]}
              </button>
            ))}
          </div>
          <div className="h-4 w-px bg-border" />
          <div className="w-56">
            <NamespaceSelector
              value={namespace}
              onChange={(value) => setNamespace(value)}
              showAll
            />
          </div>
          <div className="relative min-w-[200px] flex-1">
            <IconSearch className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
              placeholder={t('workloadImages.searchPlaceholder')}
              className="h-9 pl-8"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <IconStack2 className="size-3.5" />
            {t('workloadImages.stats.workloads', { count: workloadCount })}
          </span>
          <span className="flex items-center gap-1.5">
            <IconBox className="size-3.5" />
            {t('workloadImages.stats.containers', {
              count: filteredRows.length,
            })}
          </span>
          <span
            className={cn(
              'flex items-center gap-1.5',
              pendingChanges.length > 0 && 'font-medium text-primary'
            )}
          >
            <IconArrowsExchange className="size-3.5" />
            {t('workloadImages.stats.pending', {
              count: pendingChanges.length,
            })}
          </span>
        </div>

        {filteredRows.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 px-6 py-16 text-center">
            <IconStack2 className="size-8 text-muted-foreground/60" />
            <p className="text-sm font-medium">
              {loading
                ? t('workloadImages.empty.loading')
                : t('workloadImages.empty.title')}
            </p>
            {!loading && (
              <p className="max-w-md text-xs text-muted-foreground">
                {t('workloadImages.empty.hint')}
              </p>
            )}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b text-left text-xs text-muted-foreground">
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.type')}
                  </th>
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.name')}
                  </th>
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.namespace')}
                  </th>
                  <th className="px-3 py-2 text-right font-medium">
                    {t('workloadImages.columns.replicas')}
                  </th>
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.container')}
                  </th>
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.currentImage')}
                  </th>
                  <th className="px-3 py-2 font-medium">
                    {t('workloadImages.columns.targetImage')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {filteredRows.map((row) => {
                  const draft = drafts[row.key] ?? ''
                  const changed =
                    draft.trim().length > 0 && draft.trim() !== row.image
                  return (
                    <tr
                      key={row.key}
                      className={cn(
                        'border-b last:border-0',
                        changed && 'bg-primary/5'
                      )}
                    >
                      <td className="px-3 py-2">
                        <Badge variant="outline" className="text-[11px]">
                          {KIND_LABEL[row.kind]}
                        </Badge>
                      </td>
                      <td className="px-3 py-2">
                        <Link
                          to={`/${row.kind}/${row.namespace}/${row.name}`}
                          className="font-medium hover:underline"
                        >
                          {row.name}
                        </Link>
                      </td>
                      <td className="px-3 py-2 text-muted-foreground">
                        {row.namespace}
                      </td>
                      <td className="px-3 py-2 text-right tabular-nums text-muted-foreground">
                        {row.replicas}
                      </td>
                      <td className="px-3 py-2 text-muted-foreground">
                        {row.container}
                      </td>
                      <td className="max-w-[280px] truncate px-3 py-2 font-mono text-xs">
                        {row.image}
                      </td>
                      <td className="px-3 py-2">
                        <Input
                          value={draft}
                          onChange={(event) =>
                            setDrafts((prev) => ({
                              ...prev,
                              [row.key]: event.target.value,
                            }))
                          }
                          placeholder={row.image}
                          className="h-8 font-mono text-xs"
                          spellCheck={false}
                        />
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="rounded-lg border bg-card p-4">
        <h2 className="flex items-center gap-2 text-sm font-semibold">
          <IconInfoCircle className="size-4 text-muted-foreground" />
          {t('workloadImages.replacement.title')}
        </h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {t('workloadImages.replacement.description')}
        </p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Input
            value={fromTag}
            onChange={(event) => setFromTag(event.target.value)}
            placeholder={t('workloadImages.replacement.fromPlaceholder')}
            className="h-8 w-40 font-mono text-xs"
            spellCheck={false}
          />
          <IconArrowsExchange className="size-4 text-muted-foreground" />
          <Input
            value={toTag}
            onChange={(event) => setToTag(event.target.value)}
            placeholder={t('workloadImages.replacement.toPlaceholder')}
            className="h-8 w-40 font-mono text-xs"
            spellCheck={false}
          />
          <Button variant="outline" size="sm" onClick={applyTagReplacement}>
            {t('workloadImages.replacement.apply')}
          </Button>
          <Button variant="ghost" size="sm" onClick={resetDrafts}>
            {t('workloadImages.replacement.clear')}
          </Button>
        </div>
      </div>
    </div>
  )
}
