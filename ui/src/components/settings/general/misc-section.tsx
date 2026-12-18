import { IconKey } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import type { GeneralSectionProps } from './general-types'

export function RuntimeSection({ formData, setFormData }: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="p-3">
        <Label className="text-sm font-medium">
          {t('generalManagement.runtime.title', 'Runtime')}
        </Label>
        <p className="mt-1 text-xs text-muted-foreground">
          {t(
            'generalManagement.runtime.description',
            'Configure version checking behavior.'
          )}
        </p>
      </div>

      <div className="flex items-center justify-between border-t p-3">
        <Label htmlFor="general-enable-version-check" className="text-sm">
          {t(
            'generalManagement.runtime.form.enableVersionCheck',
            'Enable version check'
          )}
        </Label>
        <Switch
          id="general-enable-version-check"
          checked={formData.enableVersionCheck}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({
              ...prev,
              enableVersionCheck: checked,
            }))
          }
        />
      </div>
    </div>
  )
}

export function PasswordPolicySection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconKey className="h-4 w-4" />
          {t('generalManagement.passwordPolicy.title', 'Password Policy')}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            'generalManagement.passwordPolicy.description',
            'Applies to every password set through the console. Expired passwords cannot log in until an administrator resets them.'
          )}
        </p>
      </div>

      <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor="general-password-min-length">
            {t('generalManagement.passwordPolicy.minLength', 'Minimum length')}
          </Label>
          <Input
            id="general-password-min-length"
            type="number"
            min={4}
            max={128}
            value={formData.passwordMinLength}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                passwordMinLength: Number(e.target.value),
              }))
            }
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="general-password-expire-days">
            {t(
              'generalManagement.passwordPolicy.expireDays',
              'Expires after (days)'
            )}
          </Label>
          <Input
            id="general-password-expire-days"
            type="number"
            min={0}
            value={formData.passwordExpireDays}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                passwordExpireDays: Number(e.target.value),
              }))
            }
          />
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.passwordPolicy.expireDaysHint',
              '0 disables expiry'
            )}
          </p>
        </div>
        <div className="space-y-1">
          <Label htmlFor="general-password-history">
            {t(
              'generalManagement.passwordPolicy.history',
              'Reject last N reused passwords'
            )}
          </Label>
          <Input
            id="general-password-history"
            type="number"
            min={0}
            max={24}
            value={formData.passwordHistoryCount}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                passwordHistoryCount: Number(e.target.value),
              }))
            }
          />
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.passwordPolicy.historyHint',
              '0 disables the reuse check'
            )}
          </p>
        </div>
        <div className="grid grid-cols-2 gap-2">
          {(
            [
              ['uppercase', 'passwordRequireUppercase'],
              ['lowercase', 'passwordRequireLowercase'],
              ['digit', 'passwordRequireDigit'],
              ['special', 'passwordRequireSpecial'],
            ] as const
          ).map(([key, field]) => (
            <label key={field} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={formData[field]}
                onCheckedChange={(checked) =>
                  setFormData((prev) => ({
                    ...prev,
                    [field]: checked === true,
                  }))
                }
              />
              {t(`generalManagement.passwordPolicy.${key}`)}
            </label>
          ))}
        </div>
      </div>
    </div>
  )
}
