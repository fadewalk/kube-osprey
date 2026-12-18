import { useEffect, useMemo, useState } from 'react'
import { useAIChatContext } from '@/contexts/ai-chat-context'
import { IconFilter, IconSparkles } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'

import { useResources, useResourcesWatch } from '@/lib/api'
import { usePageTitle } from '@/hooks/use-page-title'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { LogViewer } from '@/components/log-viewer'

export function LogCenterPage() {
  const { t } = useTranslation()
  const { openChatWithPrompt } = useAIChatContext()
  usePageTitle(t('nav.logCenter'))

  const { data: namespaces } = useResources('namespaces', '_all')
  const namespaceItems = useMemo(() => namespaces ?? [], [namespaces])
  const [searchParams, setSearchParams] = useSearchParams()
  const [namespace, setNamespace] = useState<string>(
    () => searchParams.get('namespace') ?? ''
  )
  const [selectorInput, setSelectorInput] = useState(
    () => searchParams.get('selector') ?? ''
  )
  const [labelSelector, setLabelSelector] = useState(
    () => searchParams.get('selector') ?? ''
  )
  // Deep links from diagnostics/alerts carry a target pod to preselect.
  const [targetPod, setTargetPod] = useState(
    () => searchParams.get('pod') ?? ''
  )

  // Keep the URL shareable when the user commits a namespace/selector.
  useEffect(() => {
    const params = new URLSearchParams()
    if (namespace) params.set('namespace', namespace)
    if (labelSelector) params.set('selector', labelSelector)
    setSearchParams(params, { replace: true })
  }, [namespace, labelSelector, setSearchParams])

  const { data: pods } = useResourcesWatch('pods', namespace || undefined, {
    labelSelector: labelSelector || undefined,
    enabled: !!namespace,
  })
  const podItems = pods ?? []

  const podMissing =
    !!targetPod &&
    podItems.length > 0 &&
    !podItems.some((pod) => pod?.metadata?.name === targetPod)

  const commitSelector = () => {
    const trimmed = selectorInput.trim()
    setLabelSelector(trimmed)
  }

  const askAIAboutLogs = () => {
    const lines = ['Analyze the Kubernetes logs I am currently viewing.']
    if (namespace) lines.push(`Namespace: ${namespace}`)
    if (labelSelector) lines.push(`Label selector: ${labelSelector}`)
    if (targetPod) lines.push(`Pod: ${targetPod}`)
    lines.push(
      'Look for errors, warnings, crash loops or OOM signals and summarize the likely root cause with remediation advice.'
    )
    openChatWithPrompt(lines.join('\n'), { autoSend: true })
  }

  return (
    <div className="flex h-full min-h-0 flex-col gap-4">
      <div>
        <h1 className="text-lg font-extrabold">{t('nav.logCenter')}</h1>
        <p className="text-sm text-muted-foreground">
          {t('logCenter.description')}
        </p>
      </div>

      <Card className="py-3">
        <CardContent className="flex flex-wrap items-end gap-3 px-4">
          <div className="grid gap-1">
            <Label htmlFor="log-center-namespace">
              {t('logCenter.namespace')}
            </Label>
            <Select
              value={namespace}
              onValueChange={(value) => {
                setNamespace(value)
                setSelectorInput('')
                setLabelSelector('')
                setTargetPod('')
              }}
            >
              <SelectTrigger id="log-center-namespace" className="w-56">
                <SelectValue
                  placeholder={t('logCenter.namespacePlaceholder')}
                />
              </SelectTrigger>
              <SelectContent>
                {namespaceItems.map((ns) => (
                  <SelectItem
                    key={ns.metadata?.name}
                    value={ns.metadata?.name || ''}
                  >
                    {ns.metadata?.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid min-w-0 flex-1 gap-1">
            <Label htmlFor="log-center-selector">
              {t('logCenter.selectorLabel')}
            </Label>
            <div className="relative">
              <IconFilter className="absolute left-2 top-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                id="log-center-selector"
                className="pl-8"
                placeholder={t('logCenter.selectorHint')}
                value={selectorInput}
                disabled={!namespace}
                onChange={(e) => setSelectorInput(e.target.value)}
                onBlur={commitSelector}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    commitSelector()
                  }
                }}
              />
            </div>
          </div>
          {namespace ? (
            <span className="pb-2 text-sm text-muted-foreground">
              {t('logCenter.podCount', { count: podItems.length })}
            </span>
          ) : null}
          <Button
            variant="outline"
            size="sm"
            className="mb-1"
            disabled={!namespace}
            onClick={askAIAboutLogs}
          >
            <IconSparkles className="h-4 w-4" />
            {t('logCenter.askAI', 'Ask AI')}
          </Button>
          {podMissing ? (
            <p className="w-full text-xs text-amber-600 dark:text-amber-400">
              {t(
                'logCenter.podNotFound',
                'Pod "{{pod}}" was not found in this namespace; showing the default selection instead.',
                { pod: targetPod }
              )}
            </p>
          ) : null}
        </CardContent>
      </Card>

      {namespace ? (
        <div className="min-h-0 flex-1">
          <LogViewer
            namespace={namespace}
            pods={podItems}
            labelSelector={labelSelector || undefined}
            defaultPodName={targetPod || '_all'}
          />
        </div>
      ) : (
        <Card className="flex-1">
          <CardContent className="flex h-full items-center justify-center py-16 text-sm text-muted-foreground">
            {t('logCenter.selectNamespace')}
          </CardContent>
        </Card>
      )}
    </div>
  )
}
