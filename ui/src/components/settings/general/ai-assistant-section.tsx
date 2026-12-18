import { IconRobot, IconWebhook } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

import {
  DEFAULT_ANTHROPIC_MODEL,
  DEFAULT_MODEL,
  type GeneralSectionProps,
} from './general-types'

interface AiAgentSectionProps extends GeneralSectionProps {
  isAIManaged: boolean
}

export function AiAgentSection({
  formData,
  setFormData,
  isAIManaged,
}: AiAgentSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconRobot className="h-4 w-4" />
            {t('generalManagement.aiAgent.title', 'AI Agent')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.aiAgent.description',
              'Enable AI assistant and configure model endpoint.'
            )}
          </p>
          {isAIManaged && (
            <p className="text-xs text-muted-foreground">
              {t('generalManagement.aiAgent.managedByConfig')}
            </p>
          )}
        </div>
        <Switch
          disabled={isAIManaged}
          checked={formData.aiAgentEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({ ...prev, aiAgentEnabled: checked }))
          }
        />
      </div>

      {formData.aiAgentEnabled && (
        <div className="space-y-4 border-t p-3">
          <div className="space-y-2">
            <Label htmlFor="general-ai-provider">
              {t('common.fields.provider', 'Provider')}
            </Label>
            <Select
              disabled={isAIManaged}
              value={formData.aiProvider}
              onValueChange={(value: 'openai' | 'anthropic') =>
                setFormData((prev) => ({
                  ...prev,
                  aiProvider: value,
                  aiModel:
                    value === 'anthropic'
                      ? prev.aiModel || DEFAULT_ANTHROPIC_MODEL
                      : prev.aiModel || DEFAULT_MODEL,
                }))
              }
            >
              <SelectTrigger id="general-ai-provider">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="openai">OpenAI Compatible</SelectItem>
                <SelectItem value="anthropic">Anthropic Compatible</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label htmlFor="general-ai-model">
              {t('generalManagement.aiAgent.form.model', 'Model')}
            </Label>
            <Input
              id="general-ai-model"
              disabled={isAIManaged}
              value={formData.aiModel}
              onChange={(e) =>
                setFormData((prev) => ({
                  ...prev,
                  aiModel: e.target.value,
                }))
              }
              placeholder={
                formData.aiProvider === 'anthropic'
                  ? DEFAULT_ANTHROPIC_MODEL
                  : DEFAULT_MODEL
              }
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="general-ai-api-key">
              {t('generalManagement.aiAgent.form.apiKey', 'API Key')}
            </Label>
            <Input
              id="general-ai-api-key"
              disabled={isAIManaged}
              type="password"
              value={formData.aiApiKey}
              onChange={(e) =>
                setFormData((prev) => ({
                  ...prev,
                  aiApiKey: e.target.value,
                }))
              }
              placeholder={
                formData.aiApiKeyConfigured
                  ? t(
                      'generalManagement.aiAgent.form.apiKeyPlaceholder',
                      'Leave empty to keep current API Key'
                    )
                  : 'sk-...'
              }
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="general-ai-base-url">
              {t('generalManagement.aiAgent.form.baseUrl', 'Base URL')}
            </Label>
            <Input
              id="general-ai-base-url"
              disabled={isAIManaged}
              value={formData.aiBaseUrl}
              onChange={(e) =>
                setFormData((prev) => ({
                  ...prev,
                  aiBaseUrl: e.target.value,
                }))
              }
              placeholder={
                formData.aiProvider === 'anthropic'
                  ? 'https://api.anthropic.com'
                  : 'https://api.openai.com/v1'
              }
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="general-ai-max-tokens">
              {t('generalManagement.aiAgent.form.maxTokens', 'Max Tokens')}
            </Label>
            <Input
              id="general-ai-max-tokens"
              disabled={isAIManaged}
              type="number"
              min="1"
              max="128000"
              value={formData.aiMaxTokens}
              onChange={(e) =>
                setFormData((prev) => ({
                  ...prev,
                  aiMaxTokens: parseInt(e.target.value) || 16384,
                }))
              }
              placeholder="16384"
            />
          </div>

          <div className="flex items-start justify-between gap-3 rounded-md border p-3">
            <div className="space-y-1">
              <Label
                htmlFor="general-ai-change-plan-mode"
                className="text-sm font-medium"
              >
                {t(
                  'generalManagement.aiAgent.form.changePlanMode',
                  'Route write operations through approval'
                )}
              </Label>
              <p className="text-xs text-muted-foreground">
                {t(
                  'generalManagement.aiAgent.form.changePlanModeHint',
                  'Assistant mutations become change plans: dry-run first, then a human approves in Change Plans before anything is applied.'
                )}
              </p>
            </div>
            <Switch
              id="general-ai-change-plan-mode"
              disabled={isAIManaged}
              checked={formData.aiChangePlanMode}
              onCheckedChange={(checked) =>
                setFormData((prev) => ({
                  ...prev,
                  aiChangePlanMode: checked,
                }))
              }
            />
          </div>
        </div>
      )}
    </div>
  )
}

export function WebhookSection({ formData, setFormData }: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconWebhook className="h-4 w-4" />
            {t('generalManagement.webhook.title', 'CI/CD Webhook')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.webhook.description',
              'Route webhook-triggered helm upgrades through the change plan approval flow.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.webhookChangePlanMode}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({
              ...prev,
              webhookChangePlanMode: checked,
            }))
          }
        />
      </div>
    </div>
  )
}
