import { useMemo, useState } from 'react'
import { IconArrowLeft, IconArrowRight, IconUpload } from '@tabler/icons-react'
import { load } from 'js-yaml'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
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
import { Textarea } from '@/components/ui/textarea'

interface ClusterImportDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (config: string) => void
  isSubmitting: boolean
  error?: string
}

interface ParsedKubeconfig {
  error: string
  contexts: string[]
  server: string
}

export function parseKubeconfig(config: string): ParsedKubeconfig | null {
  if (!config.trim()) return null
  try {
    const doc = load(config) as {
      contexts?: { name?: string }[]
      clusters?: { cluster?: { server?: string } }[]
    } | null
    if (!doc || typeof doc !== 'object') {
      return {
        error: 'Not a valid kubeconfig document',
        contexts: [],
        server: '',
      }
    }
    const contexts = (doc.contexts ?? [])
      .map((context) => context?.name)
      .filter((name): name is string => Boolean(name))
    const server = doc.clusters?.[0]?.cluster?.server ?? ''
    if (contexts.length === 0) {
      return { error: 'No contexts found in kubeconfig', contexts, server }
    }
    return { error: '', contexts, server }
  } catch (parseError) {
    return {
      error: parseError instanceof Error ? parseError.message : 'Invalid YAML',
      contexts: [],
      server: '',
    }
  }
}

export function ClusterImportDialog({
  open,
  onOpenChange,
  onSubmit,
  isSubmitting,
  error,
}: ClusterImportDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open ? (
        <ClusterImportDialogContent
          onOpenChange={onOpenChange}
          onSubmit={onSubmit}
          isSubmitting={isSubmitting}
          error={error}
        />
      ) : null}
    </Dialog>
  )
}

function ClusterImportDialogContent({
  onOpenChange,
  onSubmit,
  isSubmitting,
  error,
}: Omit<ClusterImportDialogProps, 'open'>) {
  const { t } = useTranslation()
  const [config, setConfig] = useState('')
  const [fileError, setFileError] = useState('')
  const [step, setStep] = useState<1 | 2>(1)

  const parsed = useMemo(() => parseKubeconfig(config), [config])
  const canContinue = Boolean(config.trim() && parsed && !parsed.error)
  const steps: { value: 1 | 2; label: string }[] = [
    {
      value: 1,
      label: t('clusterManagement.dialog.steps.paste', 'Provide kubeconfig'),
    },
    {
      value: 2,
      label: t('clusterManagement.dialog.steps.confirm', 'Review and import'),
    },
  ]

  const handleFileSelect = async (
    event: React.ChangeEvent<HTMLInputElement>
  ) => {
    const file = event.target.files?.[0]
    if (!file) return

    try {
      setConfig(await file.text())
      setFileError('')
      setStep(1)
    } catch {
      setFileError(
        t(
          'clusterManagement.messages.fileReadError',
          'Failed to read kubeconfig file'
        )
      )
    }
  }

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault()
    if (step === 1) {
      if (canContinue) setStep(2)
      return
    }
    onSubmit(config)
  }

  return (
    <DialogContent className="sm:max-w-[640px]">
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2 text-balance">
          <IconUpload className="size-5" />
          {t('clusterManagement.dialog.importTitle', 'Import Clusters')}
        </DialogTitle>
        <DialogDescription className="text-pretty">
          {t(
            'clusterManagement.dialog.importDescription',
            'Import all Kubernetes contexts from a kubeconfig file.'
          )}
        </DialogDescription>
      </DialogHeader>

      <ol className="flex items-center gap-2 text-xs" aria-label="Import steps">
        {steps.map((item) => (
          <li
            key={item.value}
            aria-current={step === item.value ? 'step' : undefined}
            className={`flex items-center gap-1.5 rounded-full border px-2.5 py-1 ${
              step === item.value
                ? 'bg-primary text-primary-foreground border-primary'
                : 'text-muted-foreground'
            }`}
          >
            <span className="font-semibold tabular-nums">{item.value}</span>
            {item.label}
          </li>
        ))}
      </ol>

      <form onSubmit={handleSubmit}>
        {step === 1 ? (
          <div className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="cluster-import-file">
                {t('clusterManagement.dialog.importFile', 'Kubeconfig File')}
              </Label>
              <Input
                id="cluster-import-file"
                type="file"
                onChange={handleFileSelect}
              />
              <p className="text-muted-foreground text-xs text-pretty">
                {t(
                  'clusterManagement.dialog.importFileHint',
                  'Choose a kubeconfig file, or paste its content below.'
                )}
              </p>
            </div>

            <div className="space-y-2">
              <Label htmlFor="cluster-import-config">
                {t('clusterManagement.dialog.config', 'Kubeconfig')} *
              </Label>
              <Textarea
                id="cluster-import-config"
                value={config}
                onChange={(event) => {
                  setConfig(event.target.value)
                  setFileError('')
                }}
                placeholder={t(
                  'clusterManagement.dialog.configPlaceholder',
                  'Paste kubeconfig content here...'
                )}
                rows={10}
                className="font-mono text-sm"
                required
              />
            </div>

            {parsed ? (
              parsed.error ? (
                <p
                  role="alert"
                  className="text-destructive text-sm text-pretty"
                >
                  {t(
                    'clusterManagement.dialog.parseError',
                    'Kubeconfig parse failed'
                  )}
                  {': '}
                  {parsed.error}
                </p>
              ) : (
                <p className="text-muted-foreground text-sm">
                  {t(
                    'clusterManagement.dialog.detectedContexts',
                    'Detected contexts'
                  )}
                  {': '}
                  <span className="text-foreground font-medium tabular-nums">
                    {parsed.contexts.length}
                  </span>
                </p>
              )
            ) : null}

            {(fileError || error) && (
              <p role="alert" className="text-destructive text-sm text-pretty">
                {fileError || error}
              </p>
            )}
          </div>
        ) : (
          <div className="space-y-4">
            <div className="bg-muted/40 space-y-3 rounded-lg border p-3 text-sm">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-muted-foreground">
                  {t(
                    'clusterManagement.dialog.detectedContexts',
                    'Detected contexts'
                  )}
                </span>
                <span className="font-medium tabular-nums">
                  {parsed?.contexts.length ?? 0}
                </span>
              </div>
              <div className="flex flex-wrap gap-1">
                {(parsed?.contexts ?? []).slice(0, 8).map((context) => (
                  <span
                    key={context}
                    className="bg-background rounded border px-1.5 py-0.5 font-mono text-xs"
                  >
                    {context}
                  </span>
                ))}
                {(parsed?.contexts.length ?? 0) > 8 && (
                  <span className="text-muted-foreground text-xs">
                    +{(parsed?.contexts.length ?? 0) - 8}
                  </span>
                )}
              </div>
              {parsed?.server ? (
                <p className="text-muted-foreground font-mono text-xs">
                  {parsed.server}
                </p>
              ) : null}
              <p className="text-muted-foreground text-xs text-pretty">
                {t(
                  'clusterManagement.dialog.importWarning',
                  'All contexts above will be imported as separate clusters. Names come from the context names and can be edited afterwards.'
                )}
              </p>
            </div>

            {error && (
              <p role="alert" className="text-destructive text-sm text-pretty">
                {error}
              </p>
            )}
          </div>
        )}

        <DialogFooter className="mt-4">
          {step === 2 ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => setStep(1)}
              disabled={isSubmitting}
            >
              <IconArrowLeft className="size-4" />
              {t('common.actions.back', 'Back')}
            </Button>
          ) : (
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('common.actions.cancel', 'Cancel')}
            </Button>
          )}
          <Button type="submit" disabled={isSubmitting || !canContinue}>
            {step === 1 ? (
              <>
                {t('clusterManagement.dialog.next', 'Next')}
                <IconArrowRight className="size-4" />
              </>
            ) : isSubmitting ? (
              t('clusterManagement.actions.importing', 'Importing...')
            ) : (
              t('clusterManagement.actions.import', 'Import Clusters')
            )}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
