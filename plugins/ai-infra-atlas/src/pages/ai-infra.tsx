import { useCallback, useEffect, useState } from 'react'
import { apiClient } from '@kite-dev/plugin-sdk/api'
import { useCluster, usePageTitle } from '@kite-dev/plugin-sdk/hooks'
import { Badge, Button, Card, CardContent } from '@kite-dev/plugin-sdk/ui'

import { useTranslation } from '../i18n'
import styles from './ai-infra.module.css'

interface ComponentStatus {
  id: string
  name: string
  layer: string
  tags: string[]
  rel: string
  org: string
  description: string
  why?: string
  hot: boolean
  link?: string
  linkText?: string
  doc?: string
  docText?: string
  status: 'detected' | 'not_found' | 'unknown'
  health: 'healthy' | 'degraded' | 'unknown'
  evidence?: { kind: string; namespace?: string; name: string; detail?: string }[]
  detectionHint?: string
}

interface LayerStatus {
  id: string
  name: string
  description: string
  topicUrl: string
  topicLabel: string
  extraUrl?: string
  extraLabel?: string
  components: ComponentStatus[]
  total: number
  detected: number
  hotTotal: number
  hotDetected: number
}

interface StackReport {
  catalogVersion: string
  atlasUrl: string
  cluster: string
  partial: boolean
  notes?: string[]
  summary: {
    total: number
    detected: number
    unknown: number
    hotTotal: number
    hotDetected: number
    layersCovered: number
    gpuNodes: number
    nodes: number
    workloads: number
    gpuResources: number
  }
  layers: LayerStatus[]
  recommendations: {
    layer: string
    title: string
    detail: string
    topicUrl: string
  }[]
}

function statusKey(status: ComponentStatus['status']) {
  if (status === 'detected') return 'status.detected'
  if (status === 'not_found') return 'status.notFound'
  return 'status.unknown'
}

export default function AIInfraPage() {
  const { t } = useTranslation()
  usePageTitle(t('navigation.aiInfra'))
  const { currentCluster } = useCluster()
  const [selectedLayer, setSelectedLayer] = useState('L1')
  const [report, setReport] = useState<StackReport>()
  const [error, setError] = useState<string>()
  const [loading, setLoading] = useState(false)

  const load = useCallback(async () => {
    if (!currentCluster) return
    setLoading(true)
    setError(undefined)
    try {
      const data = await apiClient.get<StackReport>('/ai-infra/stack')
      setReport(data)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [currentCluster, t])

  useEffect(() => {
    void load()
  }, [load])

  const layers = report?.layers ?? []
  const layer = layers.find((item) => item.id === selectedLayer) ?? layers[0]

  return (
    <div className={styles.page}>
      <div className={styles.header}>
        <div>
          <Badge variant="secondary" className={styles.badge}>
            {t('badge')}
          </Badge>
          <h1 className={styles.title}>{t('title')}</h1>
          <p className={styles.muted}>{t('description')}</p>
        </div>
        <div className={styles.actions}>
          {report?.atlasUrl ? (
            <a
              className={styles.primaryLink}
              href={report.atlasUrl}
              target="_blank"
              rel="noopener noreferrer"
            >
              {t('openAtlas')} ↗
            </a>
          ) : null}
          <Button variant="outline" size="sm" onClick={() => void load()}>
            {t('refresh')}
          </Button>
        </div>
      </div>

      {error ? (
        <Card>
          <CardContent className={styles.errorBody}>
            {t('loadFailed')}: {error}
          </CardContent>
        </Card>
      ) : null}

      {report?.partial ? (
        <div className={styles.warn}>
          {t('partial')}
          {report.notes?.length ? ` — ${report.notes.join('; ')}` : ''}
        </div>
      ) : null}

      {loading && !report ? (
        <p className={styles.muted}>…</p>
      ) : report ? (
        <>
          <div className={styles.kpis}>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.detected')}</span>
                <span className={styles.kpiValue}>
                  {report.summary.detected}/{report.summary.total}
                </span>
                <span className={styles.kpiHint}>
                  {t('summary.unknownCount', { count: report.summary.unknown })}
                </span>
              </CardContent>
            </Card>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.hot')}</span>
                <span className={styles.kpiValue}>
                  {report.summary.hotDetected}/{report.summary.hotTotal}
                </span>
              </CardContent>
            </Card>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.layers')}</span>
                <span className={styles.kpiValue}>{report.summary.layersCovered}/7</span>
                <span className={styles.kpiHint}>
                  {t('summary.layersHint', {
                    nodes: report.summary.nodes,
                    workloads: report.summary.workloads,
                  })}
                </span>
              </CardContent>
            </Card>
            <Card>
              <CardContent className={styles.kpi}>
                <span className={styles.kpiLabel}>{t('summary.gpu')}</span>
                <span className={styles.kpiValue}>
                  {report.summary.gpuResources}
                  <span className={styles.kpiUnit}> {t('summary.gpuUnit')}</span>
                </span>
              </CardContent>
            </Card>
          </div>

          {report.recommendations.length > 0 ? (
            <Card>
              <CardContent className={styles.sectionBody}>
                <h2 className={styles.sectionTitle}>{t('recommendations.title')}</h2>
                <ul className={styles.recList}>
                  {report.recommendations.slice(0, 4).map((rec) => (
                    <li key={rec.layer} className={styles.recItem}>
                      <div>
                        <p className={styles.recTitle}>{rec.title}</p>
                        <p className={styles.muted}>{rec.detail}</p>
                      </div>
                      <a href={rec.topicUrl} target="_blank" rel="noopener noreferrer">
                        {t('recommendations.read')} ↗
                      </a>
                    </li>
                  ))}
                </ul>
              </CardContent>
            </Card>
          ) : null}

          <div className={styles.layerTabs}>
            {layers.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setSelectedLayer(item.id)}
                className={`${styles.layerTab} ${layer?.id === item.id ? styles.layerTabActive : ''}`}
              >
                <span className={styles.layerId}>{item.id}</span>
                <span className={styles.layerName}>{item.name}</span>
                <span className={styles.layerCount}>
                  {item.detected}/{item.total}
                </span>
              </button>
            ))}
          </div>

          {layer ? (
            <section className={styles.section}>
              <div className={styles.sectionHead}>
                <div>
                  <h2 className={styles.sectionTitle}>
                    {layer.id} · {layer.name}
                  </h2>
                  <p className={styles.muted}>{layer.description}</p>
                </div>
                <div className={styles.actions}>
                  <a href={layer.topicUrl} target="_blank" rel="noopener noreferrer">
                    {layer.topicLabel} ↗
                  </a>
                  {layer.extraUrl ? (
                    <a href={layer.extraUrl} target="_blank" rel="noopener noreferrer">
                      {layer.extraLabel} ↗
                    </a>
                  ) : null}
                </div>
              </div>

              <div className={styles.components}>
                {layer.components.map((component) => (
                  <Card key={component.id}>
                    <CardContent className={styles.componentBody}>
                      <div className={styles.componentHead}>
                        <div className={styles.componentTitleWrap}>
                          <span className={styles.componentName}>{component.name}</span>
                          <span className={styles.componentOrg}>
                            {[component.org, component.rel].filter(Boolean).join(' · ')}
                          </span>
                        </div>
                        <div className={styles.badges}>
                          {component.hot ? (
                            <Badge variant="secondary" className={styles.hotBadge}>
                              {t('hot')}
                            </Badge>
                          ) : null}
                          <Badge
                            variant="outline"
                            className={`${styles.statusBadge} ${styles[component.status]}`}
                          >
                            {t(statusKey(component.status))}
                          </Badge>
                        </div>
                      </div>

                      <p className={styles.description}>{component.description}</p>
                      {component.why ? (
                        <p className={styles.why}>
                          <strong>{t('why')}: </strong>
                          {component.why}
                        </p>
                      ) : null}

                      {component.status === 'detected' && component.evidence?.length ? (
                        <div className={styles.evidence}>
                          <div className={styles.evidenceHead}>
                            <span>{t('evidence')}</span>
                            {component.health === 'healthy' ? (
                              <span className={styles.healthy}>{t('health.healthy')}</span>
                            ) : component.health === 'degraded' ? (
                              <span className={styles.degraded}>{t('health.degraded')}</span>
                            ) : null}
                          </div>
                          <ul className={styles.evidenceList}>
                            {component.evidence.slice(0, 3).map((item, index) => (
                              <li key={`${item.kind}-${item.name}-${index}`}>
                                {item.kind}
                                {item.namespace ? ` ${item.namespace}/` : ' '}
                                {item.name}
                                {item.detail ? ` · ${item.detail}` : ''}
                              </li>
                            ))}
                          </ul>
                        </div>
                      ) : null}

                      {component.status === 'not_found' ? (
                        <p className={styles.hint}>{t('notFoundHint')}</p>
                      ) : null}
                      {component.status === 'unknown' && component.detectionHint ? (
                        <p className={styles.hint}>{component.detectionHint}</p>
                      ) : null}

                      <div className={styles.links}>
                        <a href={layer.topicUrl} target="_blank" rel="noopener noreferrer">
                          {t('links.topic')} ↗
                        </a>
                        {component.link ? (
                          <a href={component.link} target="_blank" rel="noopener noreferrer">
                            {component.linkText || t('links.course')} ↗
                          </a>
                        ) : null}
                        {component.doc ? (
                          <a href={component.doc} target="_blank" rel="noopener noreferrer">
                            {component.docText || t('links.doc')} ↗
                          </a>
                        ) : null}
                      </div>
                    </CardContent>
                  </Card>
                ))}
              </div>
            </section>
          ) : (
            <p className={styles.muted}>{t('empty')}</p>
          )}
        </>
      ) : null}
    </div>
  )
}