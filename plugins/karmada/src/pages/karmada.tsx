import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { apiClient } from '@kite-dev/plugin-sdk/api'
import { useCluster, usePageTitle } from '@kite-dev/plugin-sdk/hooks'
import { Button, Card, CardContent, Input } from '@kite-dev/plugin-sdk/ui'

import { useTranslation } from '../i18n'
import styles from './karmada.module.css'

const POLL_MS = 30000

interface Taint {
  key: string
  value?: string
  effect: string
}

interface KarmadaCluster {
  name: string
  syncMode?: string
  kubernetesVersion?: string
  ready: string
  readyReason?: string
  readyMessage?: string
  lastTransitionTime?: string
  totalNodes: number
  readyNodes: number
  taints?: Taint[]
  age?: string
}

interface BindingCluster {
  cluster: string
  applied: boolean
  appliedMessage?: string
}

interface KarmadaBinding {
  kind: string
  namespace?: string
  name: string
  resourceApiVersion?: string
  resourceKind: string
  resourceName: string
  resourceNamespace?: string
  scheduled: boolean
  fullyApplied: boolean
  state: string
  stateMessage?: string
  clusters: BindingCluster[]
  age?: string
}

interface KarmadaWork {
  namespace: string
  name: string
  bindingName?: string
  bindingNamespace?: string
  manifests: number
  applied: boolean
  available: boolean
  message?: string
  age?: string
}

interface KarmadaReport {
  available: boolean
  version?: string
  summary: {
    clusters: number
    readyClusters: number
    bindings: number
    unappliedBindings: number
    works: number
  }
  clusters: KarmadaCluster[]
  bindings: KarmadaBinding[]
  works: KarmadaWork[]
  bindingsTruncated?: boolean
  worksTruncated?: boolean
  notes?: string[]
}

const EMPTY_CLUSTERS: KarmadaCluster[] = []
const EMPTY_BINDINGS: KarmadaBinding[] = []
const EMPTY_WORKS: KarmadaWork[] = []

function readyLabelKey(ready: string) {
  if (ready === 'True') return 'clusters.ready'
  if (ready === 'False') return 'clusters.notReady'
  return 'clusters.unknown'
}

function stateLabelKey(state: string) {
  switch (state) {
    case 'Pending':
      return 'bindings.statePending'
    case 'Failed':
      return 'bindings.stateFailed'
    case 'Applying':
      return 'bindings.stateApplying'
    default:
      return 'bindings.stateApplied'
  }
}

function readyTone(ready: string) {
  if (ready === 'True') return styles.toneOk
  if (ready === 'False') return styles.toneBad
  return styles.toneWarn
}

function stateTone(state: string) {
  if (state === 'Applied') return styles.toneOk
  if (state === 'Failed') return styles.toneBad
  if (state === 'Applying') return styles.toneInfo
  return styles.toneWarn
}

export default function KarmadaPage() {
  const { t } = useTranslation()
  const { currentCluster } = useCluster()
  usePageTitle(t('navigation.karmada'))

  const [report, setReport] = useState<KarmadaReport>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string>()
  const [filter, setFilter] = useState('')
  const alive = useRef(true)

  const load = useCallback(async () => {
    if (!currentCluster) return
    try {
      const next = await apiClient.get<KarmadaReport>('/karmada/overview')
      if (!alive.current) return
      setReport(next)
      setError(undefined)
    } catch (err) {
      if (!alive.current) return
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      if (alive.current) setLoading(false)
    }
  }, [currentCluster])

  useEffect(() => {
    alive.current = true
    setLoading(true)
    setReport(undefined)
    void load()
    const timer = setInterval(() => void load(), POLL_MS)
    return () => {
      alive.current = false
      clearInterval(timer)
    }
  }, [load])

  const clusters = report?.clusters ?? EMPTY_CLUSTERS
  const bindings = report?.bindings ?? EMPTY_BINDINGS
  const works = report?.works ?? EMPTY_WORKS

  const filteredBindings = useMemo(() => {
    const q = filter.trim().toLowerCase()
    if (!q) return bindings
    return bindings.filter((binding) =>
      [
        binding.resourceKind,
        binding.resourceName,
        binding.resourceNamespace,
        binding.kind,
        binding.namespace,
        binding.name,
        ...(binding.clusters ?? []).map((cluster) => cluster.cluster),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
        .includes(q)
    )
  }, [bindings, filter])

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div>
          <h1 className={styles.title}>{t('title')}</h1>
          <p className={styles.muted}>{t('description')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          {t('actions.refresh')}
        </Button>
      </header>

      {error ? (
        <Card>
          <CardContent className={styles.errorBody}>
            <p role="alert">
              {t('error')} {error}
            </p>
          </CardContent>
        </Card>
      ) : null}

      {loading && !report ? (
        <p className={styles.loading}>{t('loading')}</p>
      ) : null}

      {report && !report.available ? (
        <Card>
          <CardContent className={styles.empty}>
            <p className={styles.emptyTitle}>{t('notInstalled.title')}</p>
            <p className={styles.muted}>{t('notInstalled.description')}</p>
            {report.notes && report.notes.length > 0 ? (
              <ul className={styles.notes}>
                {report.notes.map((note) => (
                  <li key={note}>{note}</li>
                ))}
              </ul>
            ) : null}
          </CardContent>
        </Card>
      ) : null}

      {report?.available ? (
        <>
          {report.notes && report.notes.length > 0 ? (
            <Card>
              <CardContent className={styles.noteBody}>
                <ul className={styles.notes}>
                  {report.notes.map((note) => (
                    <li key={note}>{note}</li>
                  ))}
                </ul>
              </CardContent>
            </Card>
          ) : null}

          <div className={styles.kpis}>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.clusters')}</span>
                <span className={styles.kpiValue}>{report.summary.clusters}</span>
                <span className={styles.muted}>
                  {t('summary.readyClusters', {
                    n: report.summary.readyClusters,
                    total: report.summary.clusters,
                  })}
                </span>
              </CardContent>
            </Card>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.bindings')}</span>
                <span className={styles.kpiValue}>{report.summary.bindings}</span>
                <span
                  className={
                    report.summary.unappliedBindings > 0
                      ? styles.warnText
                      : styles.muted
                  }
                >
                  {t('summary.unapplied', { n: report.summary.unappliedBindings })}
                </span>
              </CardContent>
            </Card>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.works')}</span>
                <span className={styles.kpiValue}>{report.summary.works}</span>
                <span className={styles.muted}>{t('summary.worksHint')}</span>
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardContent className={styles.section}>
              <div>
                <h2 className={styles.sectionTitle}>{t('clusters.title')}</h2>
                <p className={styles.muted}>{t('clusters.description')}</p>
              </div>
              {clusters.length === 0 ? (
                <p className={styles.muted}>{t('clusters.empty')}</p>
              ) : (
                <div className={styles.clusterGrid}>
                  {clusters.map((cluster) => {
                    const ready = cluster.ready || 'Unknown'
                    return (
                      <div key={cluster.name} className={styles.clusterCard}>
                        <div className={styles.clusterHead}>
                          <div className={styles.clusterTitle}>
                            <span className={styles.mono}>{cluster.name}</span>
                            <span className={styles.metaLine}>
                              {cluster.readyReason || t(readyLabelKey(ready))}
                              {cluster.readyMessage
                                ? ` · ${cluster.readyMessage}`
                                : ''}
                            </span>
                          </div>
                          <span
                            className={`${styles.badge} ${readyTone(ready)}`}
                          >
                            {t(readyLabelKey(ready))}
                          </span>
                        </div>
                        <div className={styles.metaRow}>
                          {cluster.syncMode ? (
                            <span>
                              {t('clusters.syncMode')}:{' '}
                              <span className={styles.mono}>
                                {cluster.syncMode}
                              </span>
                            </span>
                          ) : null}
                          {cluster.kubernetesVersion ? (
                            <span className={styles.mono}>
                              {cluster.kubernetesVersion}
                            </span>
                          ) : null}
                          <span>
                            {t('clusters.nodes')}:{' '}
                            {t('clusters.nodesValue', {
                              ready: cluster.readyNodes,
                              total: cluster.totalNodes,
                            })}
                          </span>
                          {cluster.age ? (
                            <span>{t('clusters.age', { age: cluster.age })}</span>
                          ) : null}
                        </div>
                        {cluster.taints && cluster.taints.length > 0 ? (
                          <div className={styles.chips}>
                            {cluster.taints.map((taint) => (
                              <span
                                key={`${taint.key}-${taint.effect}`}
                                className={`${styles.chip} ${styles.chipWarn}`}
                                title={`${taint.key}${taint.value ? `=${taint.value}` : ''}:${taint.effect}`}
                              >
                                {taint.key}
                                {taint.value ? `=${taint.value}` : ''}:
                                {taint.effect}
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                    )
                  })}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardContent className={styles.section}>
              <div className={styles.sectionHead}>
                <div>
                  <h2 className={styles.sectionTitle}>{t('bindings.title')}</h2>
                  <p className={styles.muted}>{t('bindings.description')}</p>
                </div>
                <Input
                  className={styles.filter}
                  value={filter}
                  onChange={(event) => setFilter(event.target.value)}
                  placeholder={t('bindings.filter')}
                />
              </div>
              {bindings.length === 0 ? (
                <p className={styles.muted}>{t('bindings.empty')}</p>
              ) : filteredBindings.length === 0 ? (
                <p className={styles.muted}>{t('bindings.noMatch')}</p>
              ) : (
                <div className={styles.tableWrap}>
                  <table className={styles.table}>
                    <thead>
                      <tr>
                        <th>{t('bindings.workload')}</th>
                        <th>{t('bindings.distribution')}</th>
                        <th>{t('bindings.state')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {filteredBindings.map((binding) => (
                        <tr
                          key={`${binding.kind}-${binding.namespace ?? ''}-${binding.name}`}
                        >
                          <td>
                            <div className={styles.mono}>
                              {binding.resourceKind}/{binding.resourceName}
                            </div>
                            <div className={styles.metaLine}>
                              {binding.resourceNamespace ||
                                t('bindings.scopeCluster')}{' '}
                              · {binding.kind}
                              {binding.namespace
                                ? ` ${binding.namespace}/${binding.name}`
                                : ''}
                            </div>
                          </td>
                          <td>
                            <div className={styles.chips}>
                              {(binding.clusters ?? []).length === 0 ? (
                                <span className={styles.muted}>—</span>
                              ) : (
                                (binding.clusters ?? []).map((cluster) => (
                                  <span
                                    key={cluster.cluster}
                                    className={`${styles.chip} ${
                                      cluster.applied
                                        ? styles.toneOk
                                        : styles.toneWarn
                                    }`}
                                    title={
                                      cluster.appliedMessage ||
                                      (cluster.applied
                                        ? t('bindings.applied')
                                        : t('bindings.notApplied'))
                                    }
                                  >
                                    <span className={styles.dot} />
                                    {cluster.cluster}
                                  </span>
                                ))
                              )}
                            </div>
                          </td>
                          <td>
                            <span
                              className={`${styles.badge} ${stateTone(binding.state)}`}
                              title={binding.stateMessage}
                            >
                              {t(stateLabelKey(binding.state))}
                            </span>
                            {binding.stateMessage ? (
                              <div
                                className={styles.metaLine}
                                title={binding.stateMessage}
                              >
                                {binding.stateMessage}
                              </div>
                            ) : null}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              {report.bindingsTruncated ? (
                <p className={styles.metaLine}>
                  {t('bindings.truncated', { n: bindings.length })}
                </p>
              ) : null}
            </CardContent>
          </Card>

          <Card>
            <CardContent className={styles.section}>
              <div>
                <h2 className={styles.sectionTitle}>{t('works.title')}</h2>
                <p className={styles.muted}>{t('works.description')}</p>
              </div>
              {works.length === 0 ? (
                <p className={styles.muted}>{t('works.empty')}</p>
              ) : (
                <div className={`${styles.tableWrap} ${styles.tableScroll}`}>
                  <table className={styles.table}>
                    <thead>
                      <tr>
                        <th>{t('works.name')}</th>
                        <th>{t('works.binding')}</th>
                        <th>{t('works.manifests')}</th>
                        <th>{t('works.phase')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {works.map((work) => (
                        <tr key={`${work.namespace}/${work.name}`}>
                          <td>
                            <div className={styles.mono}>
                              {work.namespace}/{work.name}
                            </div>
                            {work.age ? (
                              <div className={styles.metaLine}>
                                {t('works.age', { age: work.age })}
                              </div>
                            ) : null}
                          </td>
                          <td className={styles.mono}>
                            {work.bindingName
                              ? `${work.bindingNamespace ? `${work.bindingNamespace}/` : ''}${work.bindingName}`
                              : '—'}
                          </td>
                          <td>{work.manifests}</td>
                          <td>
                            <div className={styles.chips}>
                              <span
                                className={`${styles.badge} ${
                                  work.applied ? styles.toneOk : styles.toneWarn
                                }`}
                              >
                                {t('works.applied')}
                              </span>
                              <span
                                className={`${styles.badge} ${
                                  work.available
                                    ? styles.toneOk
                                    : styles.toneWarn
                                }`}
                              >
                                {t('works.available')}
                              </span>
                              {work.message ? (
                                <span
                                  className={styles.metaLine}
                                  title={work.message}
                                >
                                  {work.message}
                                </span>
                              ) : null}
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              {report.worksTruncated ? (
                <p className={styles.metaLine}>
                  {t('works.truncated', { n: works.length })}
                </p>
              ) : null}
            </CardContent>
          </Card>
        </>
      ) : null}
    </main>
  )
}