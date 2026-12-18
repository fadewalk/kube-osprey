import {
  IconApi,
  IconDatabase,
  IconPuzzle,
  IconServer,
} from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import type { GeneralSectionProps } from './general-types'

export function McpSection({ formData, setFormData }: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconApi className="h-4 w-4" />
            {t('generalManagement.mcp.title', 'MCP Server')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.mcp.description',
              'Let external MCP clients operate clusters read-only with API Keys under each user’s RBAC.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.mcpEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({ ...prev, mcpEnabled: checked }))
          }
        />
      </div>

      {formData.mcpEnabled && (
        <div className="space-y-4 border-t p-3">
          <div className="space-y-2">
            <Label htmlFor="general-mcp-rate-limit">
              {t(
                'generalManagement.mcp.form.rateLimit',
                'Rate limit (calls per user per minute)'
              )}
            </Label>
            <Input
              id="general-mcp-rate-limit"
              type="number"
              min="1"
              max="10000"
              value={formData.mcpRateLimitPerMinute}
              onChange={(e) =>
                setFormData((prev) => ({
                  ...prev,
                  mcpRateLimitPerMinute: parseInt(e.target.value) || 60,
                }))
              }
              placeholder="60"
            />
          </div>

          <div className="space-y-2 rounded-md bg-muted/50 p-3 text-xs">
            <div className="space-y-1">
              <span className="font-medium">
                {t('generalManagement.mcp.form.endpoint', 'Endpoint URL')}
              </span>
              <code className="block break-all font-mono text-muted-foreground">
                {`${window.location.origin}${import.meta.env.BASE_URL}api/v1/mcp`}
              </code>
            </div>
            <div className="space-y-1">
              <span className="font-medium">
                {t('generalManagement.mcp.form.auth', 'Authentication header')}
              </span>
              <code className="block break-all font-mono text-muted-foreground">
                Authorization: kubeosprey&lt;your-api-key&gt;
              </code>
            </div>
            <p className="text-muted-foreground">
              {t(
                'generalManagement.mcp.form.hint',
                'Every tool call is audited and evaluated against the API key owner’s RBAC permissions.'
              )}
            </p>
            <Link
              to="/settings?tab=apikeys"
              className="inline-block font-medium text-primary underline-offset-4 hover:underline"
            >
              {t(
                'generalManagement.mcp.form.createApiKey',
                'Create an API Key'
              )}
            </Link>
          </div>
        </div>
      )}
    </div>
  )
}

export function SyncEngineSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconDatabase className="h-4 w-4" />
            {t('generalManagement.syncEngine.title', 'Resource Sync Engine')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.syncEngine.description',
              'Mirror whitelisted resource types into the database so lists, search and topology stay available without touching the API server.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.syncEngineEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({
              ...prev,
              syncEngineEnabled: checked,
            }))
          }
        />
      </div>

      {formData.syncEngineEnabled && (
        <div className="space-y-2 border-t p-3">
          <Label htmlFor="general-sync-resources">
            {t(
              'generalManagement.syncEngine.form.resources',
              'Resource whitelist (comma-separated)'
            )}
          </Label>
          <Input
            id="general-sync-resources"
            value={formData.syncEngineResources}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                syncEngineResources: e.target.value,
              }))
            }
            placeholder="pods, deployments, statefulsets, daemonsets, replicasets, jobs, services, ingresses, configmaps, nodes, namespaces, events"
          />
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.syncEngine.form.hint',
              'Leave empty for the default whitelist. Secrets are excluded by default and are stored as-is if added explicitly.'
            )}
          </p>
        </div>
      )}
    </div>
  )
}

export function PluginCatalogSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconPuzzle className="h-4 w-4" />
          {t('generalManagement.pluginCatalog.title')}
        </Label>
        <p
          id="general-plugin-catalog-description"
          className="text-xs text-muted-foreground"
        >
          {t('generalManagement.pluginCatalog.description')}
        </p>
      </div>

      <div className="mt-3 space-y-2">
        <Label htmlFor="general-plugin-catalog-url">
          {t('generalManagement.pluginCatalog.url')}
        </Label>
        <Input
          id="general-plugin-catalog-url"
          type="url"
          value={formData.pluginCatalogUrl}
          onChange={(e) =>
            setFormData((prev) => ({
              ...prev,
              pluginCatalogUrl: e.target.value,
            }))
          }
          placeholder="https://example.com/catalog.json"
          aria-describedby="general-plugin-catalog-description"
        />
      </div>
    </div>
  )
}

interface AllowedImageRegistriesSectionProps extends GeneralSectionProps {
  isAllowedImageRegistriesManaged: boolean
}

export function AllowedImageRegistriesSection({
  formData,
  setFormData,
  isAllowedImageRegistriesManaged,
}: AllowedImageRegistriesSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconServer className="h-4 w-4" />
          {t(
            'generalManagement.allowedImageRegistries.title',
            'Allowed Private Image Registries'
          )}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            'generalManagement.allowedImageRegistries.description',
            'Allow image tag lookups against private or internal registries (one per line, e.g. harbor.internal, 10.0.0.5:5000, *.corp.local). Public registries are allowed by default.'
          )}
        </p>
        {isAllowedImageRegistriesManaged && (
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.allowedImageRegistries.managedByConfig',
              'Allowed image registries are managed by the configuration file and are read-only here.'
            )}
          </p>
        )}
      </div>

      <div className="mt-3 space-y-2">
        <Label htmlFor="general-allowed-image-registries">
          {t(
            'generalManagement.allowedImageRegistries.form.registries',
            'Registries'
          )}
        </Label>
        <Textarea
          id="general-allowed-image-registries"
          disabled={isAllowedImageRegistriesManaged}
          value={formData.allowedImageRegistries}
          onChange={(e) =>
            setFormData((prev) => ({
              ...prev,
              allowedImageRegistries: e.target.value,
            }))
          }
          placeholder={t(
            'generalManagement.allowedImageRegistries.form.placeholder',
            'harbor.internal\n10.0.0.5:5000\n*.corp.local'
          )}
        />
      </div>
    </div>
  )
}
