import { IconCoin, IconMessage, IconPalette } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import type { GeneralSectionProps } from './general-types'

export function FinOpsDisplaySection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between gap-3 p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconCoin className="h-4 w-4" />
            {t(
              'generalManagement.finopsCost.title',
              'Show FinOps GPU Cost Estimates'
            )}
          </Label>
          <p className="max-w-2xl text-xs text-muted-foreground">
            {t(
              'generalManagement.finopsCost.description',
              'Turn off to hide hourly/monthly estimated costs, the currency switch, per-card rate settings and money columns in exports across the console. Best for self-hosted fleets that do not track cloud bills; card counts and compute efficiency stay visible.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.finopsCostDisplayEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({
              ...prev,
              finopsCostDisplayEnabled: checked,
            }))
          }
        />
      </div>
    </div>
  )
}

export function BrandingSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconPalette className="h-4 w-4" />
          {t('generalManagement.branding.title', 'Branding')}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            'generalManagement.branding.description',
            'Override the site name and logo shown on the login page and sidebar. Leave empty to keep the KubeOsprey defaults.'
          )}
        </p>
      </div>

      <div className="mt-3 grid gap-3 md:grid-cols-2">
        <div className="space-y-2">
          <Label htmlFor="general-site-title">
            {t('generalManagement.branding.siteTitle', 'Site Title')}
          </Label>
          <Input
            id="general-site-title"
            value={formData.siteTitle}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                siteTitle: e.target.value,
              }))
            }
            placeholder={t(
              'generalManagement.branding.siteTitlePlaceholder',
              'Leave empty to use "KubeOsprey"'
            )}
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="general-site-logo">
            {t('generalManagement.branding.siteLogo', 'Logo URL')}
          </Label>
          <Input
            id="general-site-logo"
            value={formData.siteLogo}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                siteLogo: e.target.value,
              }))
            }
            placeholder={t(
              'generalManagement.branding.siteLogoPlaceholder',
              'Leave empty to use the KubeOsprey logo'
            )}
          />
        </div>
      </div>
    </div>
  )
}

export function LoginPromptSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconMessage className="h-4 w-4" />
          {t('generalManagement.loginPrompt.title', 'Login Prompt')}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            'generalManagement.loginPrompt.description',
            'Show a custom message on the login page.'
          )}
        </p>
      </div>

      <div className="mt-3 space-y-2">
        <Label htmlFor="general-login-prompt">
          {t('generalManagement.loginPrompt.form.message', 'Message')}
        </Label>
        <Textarea
          id="general-login-prompt"
          value={formData.loginPrompt}
          onChange={(e) =>
            setFormData((prev) => ({
              ...prev,
              loginPrompt: e.target.value,
            }))
          }
          placeholder={t(
            'generalManagement.loginPrompt.form.placeholder',
            'Leave empty to hide the login prompt'
          )}
        />
      </div>
    </div>
  )
}
