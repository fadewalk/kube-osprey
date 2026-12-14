import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconAlertTriangle,
  IconCheck,
  IconCopy,
  IconKey,
  IconRefresh,
  IconShieldLock,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  fetchTokenStatus,
  rotateTokenSecret,
  type TokenStatus,
} from '@/lib/api/governance'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'

const CONFIRM_PHRASE = 'ROTATE'

function sourceLabel(
  source: TokenStatus['secretSource'],
  t: (key: string) => string
) {
  switch (source) {
    case 'database':
      return t('settings.token.source.database')
    case 'environment':
      return t('settings.token.source.environment')
    case 'generated':
      return t('settings.token.source.generated')
    default:
      return t('settings.token.source.default')
  }
}

export function AuthTokenSettings() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [confirm, setConfirm] = useState('')
  const [copied, setCopied] = useState(false)

  const { data, isLoading } = useQuery({
    queryKey: ['auth-token-status'],
    queryFn: fetchTokenStatus,
  })

  const rotate = useMutation({
    mutationFn: () => rotateTokenSecret(confirm.trim()),
    onSuccess: (result) => {
      toast.success(
        t('settings.token.rotate.success').replace(
          '{{fingerprint}}',
          result.secretFingerprint
        )
      )
      setConfirm('')
      void queryClient.invalidateQueries({ queryKey: ['auth-token-status'] })
    },
    onError: (error: Error) => {
      toast.error(error.message)
    },
  })

  const copyFingerprint = async () => {
    if (!data?.secretFingerprint) return
    try {
      await navigator.clipboard.writeText(data.secretFingerprint)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error(t('settings.token.copyFailed'))
    }
  }

  if (isLoading || !data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-40 w-full" />
        <Skeleton className="h-52 w-full" />
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <IconShieldLock className="size-4 text-muted-foreground" />
            {t('settings.token.statusTitle')}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-sm text-muted-foreground">
            {t('settings.token.statusDescription')}
          </p>
          <dl className="grid gap-4 sm:grid-cols-2">
            <div>
              <dt className="text-xs text-muted-foreground">
                {t('settings.token.algorithm')}
              </dt>
              <dd className="mt-1 font-mono text-sm">{data.algorithm}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">
                {t('settings.token.expiration')}
              </dt>
              <dd className="mt-1 text-sm">
                {t('settings.token.expirationValue')
                  .replace('{{hours}}', String(data.expirationHours))
                  .replace('{{seconds}}', String(data.cookieMaxAgeSeconds))}
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">
                {t('settings.token.sourceLabel')}
              </dt>
              <dd className="mt-1 flex items-center gap-2 text-sm">
                <Badge variant="outline">
                  {sourceLabel(data.secretSource, t)}
                </Badge>
                <span className="text-muted-foreground">
                  {t('settings.token.lengthValue').replace(
                    '{{length}}',
                    String(data.secretLength)
                  )}
                </span>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">
                {t('settings.token.fingerprint')}
              </dt>
              <dd className="mt-1 flex items-center gap-2">
                <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {data.secretFingerprint}
                </code>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 px-2"
                  onClick={() => void copyFingerprint()}
                >
                  {copied ? (
                    <IconCheck className="size-3.5" />
                  ) : (
                    <IconCopy className="size-3.5" />
                  )}
                  {t('common.actions.copy')}
                </Button>
              </dd>
            </div>
          </dl>
          <p className="text-xs text-muted-foreground">
            {t('settings.token.fingerprintHint')}
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <IconKey className="size-4 text-muted-foreground" />
            {t('settings.token.rotateTitle')}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/5 p-3 text-sm">
            <IconAlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600" />
            <div className="space-y-1">
              <p className="font-medium text-amber-700 dark:text-amber-500">
                {t('settings.token.rotateWarningTitle')}
              </p>
              <p className="text-muted-foreground">
                {t('settings.token.rotateWarning')}
              </p>
            </div>
          </div>

          {data.rotatable ? (
            <div className="flex flex-wrap items-end gap-3">
              <div className="w-56 space-y-1.5">
                <Label htmlFor="rotate-confirm">
                  {t('settings.token.confirmLabel').replace(
                    '{{phrase}}',
                    CONFIRM_PHRASE
                  )}
                </Label>
                <Input
                  id="rotate-confirm"
                  value={confirm}
                  onChange={(event) => setConfirm(event.target.value)}
                  placeholder={CONFIRM_PHRASE}
                  className="font-mono"
                  autoComplete="off"
                  spellCheck={false}
                />
              </div>
              <Button
                variant="destructive"
                disabled={
                  rotate.isPending || confirm.trim() !== CONFIRM_PHRASE
                }
                onClick={() => rotate.mutate()}
              >
                <IconRefresh
                  className={rotate.isPending ? 'size-4 animate-spin' : 'size-4'}
                />
                {rotate.isPending
                  ? t('settings.token.rotating')
                  : t('settings.token.rotateAction')}
              </Button>
            </div>
          ) : (
            <div className="rounded-md border bg-muted/40 p-3 text-sm">
              <p className="font-medium">
                {t('settings.token.blockedTitle')}
              </p>
              <p className="mt-1 text-muted-foreground">
                {t('settings.token.blockedHint')}
              </p>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}