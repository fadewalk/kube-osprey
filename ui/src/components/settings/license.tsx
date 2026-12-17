import { useState } from 'react'
import {
  IconAlertTriangle,
  IconCertificate,
  IconCircleCheck,
  IconFileCode,
  IconTrash,
  IconUpload,
} from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  fetchLicense,
  removeLicense,
  saveLicense,
  type LicenseStatus,
} from '@/lib/api/governance'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'

const STATUS_STYLES: Record<LicenseStatus, string> = {
  community: 'border-muted-foreground/30 text-muted-foreground',
  active: 'border-emerald-500/40 text-emerald-600',
  expiring: 'border-amber-500/40 text-amber-600',
  expired: 'border-destructive/40 text-destructive',
}

export function LicenseSettings() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [content, setContent] = useState('')

  const { data, isLoading } = useQuery({
    queryKey: ['license'],
    queryFn: fetchLicense,
  })

  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: ['license'] })

  const saveMutation = useMutation({
    mutationFn: () => saveLicense(content),
    onSuccess: (license) => {
      toast.success(
        t('settings.license.import.success').replace(
          '{{licensee}}',
          license.licensee ?? ''
        )
      )
      setContent('')
      void invalidate()
    },
    onError: (error: Error) => toast.error(error.message),
  })

  const removeMutation = useMutation({
    mutationFn: removeLicense,
    onSuccess: () => {
      toast.success(t('settings.license.remove.success'))
      void invalidate()
    },
    onError: (error: Error) => toast.error(error.message),
  })

  if (isLoading || !data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-44 w-full" />
        <Skeleton className="h-56 w-full" />
      </div>
    )
  }

  const isCommunity = data.status === 'community'

  const statusLabel = () => {
    switch (data.status) {
      case 'active':
        return t('settings.license.status.active')
      case 'expiring':
        return t('settings.license.status.expiring')
      case 'expired':
        return t('settings.license.status.expired')
      default:
        return t('settings.license.status.community')
    }
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center justify-between gap-3 text-base">
            <span className="flex items-center gap-2">
              <IconCertificate className="size-4 text-muted-foreground" />
              {t('settings.license.statusTitle')}
            </span>
            <Badge variant="outline" className={cn(STATUS_STYLES[data.status])}>
              {statusLabel()}
            </Badge>
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {isCommunity ? (
            <div className="space-y-2">
              <p className="text-sm">{t('settings.license.communityTitle')}</p>
              <p className="text-sm text-muted-foreground">
                {t('settings.license.communityHint')}
              </p>
            </div>
          ) : (
            <>
              <dl className="grid gap-4 sm:grid-cols-2">
                <div>
                  <dt className="text-xs text-muted-foreground">
                    {t('settings.license.licensee')}
                  </dt>
                  <dd className="mt-1 text-sm font-medium">{data.licensee}</dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">
                    {t('settings.license.maxNodes')}
                  </dt>
                  <dd className="mt-1 text-sm">
                    {data.maxNodes === 0
                      ? t('settings.license.unlimited')
                      : data.maxNodes}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">
                    {t('settings.license.issuedAt')}
                  </dt>
                  <dd className="mt-1 text-sm">
                    {data.issuedAt
                      ? new Date(data.issuedAt).toLocaleDateString()
                      : '-'}
                  </dd>
                </div>
                <div>
                  <dt className="text-xs text-muted-foreground">
                    {t('settings.license.expiresAt')}
                  </dt>
                  <dd className="mt-1 flex items-center gap-2 text-sm">
                    {data.expiresAt
                      ? new Date(data.expiresAt).toLocaleDateString()
                      : '-'}
                    <span className="text-muted-foreground">
                      {t('settings.license.daysRemaining').replace(
                        '{{days}}',
                        String(data.daysRemaining)
                      )}
                    </span>
                  </dd>
                </div>
              </dl>

              {(data.status === 'expiring' || data.status === 'expired') && (
                <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/5 p-3 text-sm">
                  <IconAlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-600" />
                  <p className="text-muted-foreground">
                    {data.status === 'expired'
                      ? t('settings.license.expiredHint')
                      : t('settings.license.expiringHint')}
                  </p>
                </div>
              )}

              <div>
                <p className="text-xs text-muted-foreground">
                  {t('settings.license.features')}
                </p>
                {data.features.length === 0 ? (
                  <p className="mt-1 text-sm text-muted-foreground">
                    {t('settings.license.noFeatures')}
                  </p>
                ) : (
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {data.features.map((feature) => (
                      <Badge
                        key={feature}
                        variant="secondary"
                        className="font-mono text-[11px]"
                      >
                        {feature}
                      </Badge>
                    ))}
                  </div>
                )}
              </div>

              {data.fingerprint && (
                <p className="text-xs text-muted-foreground">
                  {t('settings.license.fingerprint')}:{' '}
                  <code className="rounded bg-muted px-1.5 py-0.5 font-mono">
                    {data.fingerprint}
                  </code>
                </p>
              )}

              <Button
                variant="ghost"
                size="sm"
                className="text-destructive hover:text-destructive"
                disabled={removeMutation.isPending}
                onClick={() => removeMutation.mutate()}
              >
                <IconTrash className="size-4" />
                {t('settings.license.removeAction')}
              </Button>
            </>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <IconFileCode className="size-4 text-muted-foreground" />
            {t('settings.license.importTitle')}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <p className="text-sm text-muted-foreground">
            {t('settings.license.importDescription')}
          </p>
          <Textarea
            value={content}
            onChange={(event) => setContent(event.target.value)}
            placeholder={t('settings.license.importPlaceholder')}
            className="min-h-32 font-mono text-xs"
            spellCheck={false}
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button
              disabled={saveMutation.isPending || content.trim().length === 0}
              onClick={() => saveMutation.mutate()}
            >
              <IconUpload className="size-4" />
              {saveMutation.isPending
                ? t('settings.license.import.submitting')
                : t('settings.license.import.submit')}
            </Button>
            <Button
              variant="outline"
              disabled={content.length === 0}
              onClick={() => setContent('')}
            >
              {t('common.actions.clear')}
            </Button>
            <span className="flex items-center gap-1 text-xs text-muted-foreground">
              <IconCircleCheck className="size-3.5" />
              {t('settings.license.localVerification')}
            </span>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
