import { useEffect, useState } from 'react'
import { IconSettings } from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  GeneralSettingUpdateRequest,
  updateGeneralSetting,
  useGeneralSetting,
} from '@/lib/api'
import { translateError } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

import { AiAgentSection, WebhookSection } from './general/ai-assistant-section'
import {
  BrandingSection,
  FinOpsDisplaySection,
  LoginPromptSection,
} from './general/display-section'
import {
  DEFAULT_ANTHROPIC_MODEL,
  DEFAULT_CLUSTER_AGENT_IMAGE,
  DEFAULT_KUBECTL_IMAGE,
  DEFAULT_MODEL,
  DEFAULT_NODE_TERMINAL_IMAGE,
  type GeneralSettingsFormData,
} from './general/general-types'
import {
  AllowedImageRegistriesSection,
  McpSection,
  PluginCatalogSection,
  SyncEngineSection,
} from './general/integrations-section'
import { PasswordPolicySection, RuntimeSection } from './general/misc-section'
import {
  ClusterAgentSection,
  KubectlSection,
  NodeTerminalSection,
} from './general/terminal-agent-section'

export function GeneralManagement() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { data, isLoading } = useGeneralSetting()
  const isAIManaged = data?.aiManaged ?? false
  const isAllowedImageRegistriesManaged =
    data?.allowedImageRegistriesManaged ?? false
  const [formData, setFormData] = useState<GeneralSettingsFormData>({
    aiAgentEnabled: false,
    aiProvider: 'openai',
    aiModel: DEFAULT_MODEL,
    aiApiKey: '',
    aiApiKeyConfigured: false,
    aiBaseUrl: '',
    aiMaxTokens: 16384,
    aiChangePlanMode: false,
    webhookChangePlanMode: false,
    kubectlEnabled: false,
    kubectlImage: DEFAULT_KUBECTL_IMAGE,
    kubectlPermissionMode: 'operator',
    kubectlClusterRole: '',
    nodeTerminalEnabled: false,
    nodeTerminalImage: DEFAULT_NODE_TERMINAL_IMAGE,
    clusterAgentImage: DEFAULT_CLUSTER_AGENT_IMAGE,
    pluginCatalogUrl: '',
    allowedImageRegistries: '',
    mcpEnabled: false,
    mcpRateLimitPerMinute: 60,
    syncEngineEnabled: false,
    syncEngineResources: '',
    finopsCostDisplayEnabled: true,
    enableVersionCheck: true,
    loginPrompt: '',
    siteTitle: '',
    siteLogo: '',
    passwordExpireDays: 0,
    passwordMinLength: 8,
    passwordRequireUppercase: false,
    passwordRequireLowercase: false,
    passwordRequireDigit: false,
    passwordRequireSpecial: false,
    passwordHistoryCount: 0,
  })

  useEffect(() => {
    if (!data) return
    setFormData({
      aiAgentEnabled: data.aiAgentEnabled,
      aiProvider: data.aiProvider || 'openai',
      aiModel: data.aiModel || DEFAULT_MODEL,
      aiApiKey: '',
      aiApiKeyConfigured: data.aiApiKeyConfigured ?? false,
      aiBaseUrl: data.aiBaseUrl || '',
      aiMaxTokens: data.aiMaxTokens || 16384,
      aiChangePlanMode: data.aiChangePlanMode ?? false,
      webhookChangePlanMode: data.webhookChangePlanMode ?? false,
      kubectlEnabled: data.kubectlEnabled ?? false,
      kubectlImage: data.kubectlImage || DEFAULT_KUBECTL_IMAGE,
      kubectlPermissionMode: data.kubectlPermissionMode || 'operator',
      kubectlClusterRole: data.kubectlClusterRole || '',
      nodeTerminalEnabled: data.nodeTerminalEnabled ?? false,
      nodeTerminalImage: data.nodeTerminalImage || DEFAULT_NODE_TERMINAL_IMAGE,
      clusterAgentImage: data.clusterAgentImage || DEFAULT_CLUSTER_AGENT_IMAGE,
      pluginCatalogUrl: data.pluginCatalogUrl,
      allowedImageRegistries: (data.allowedImageRegistries || []).join('\n'),
      mcpEnabled: data.mcpEnabled ?? false,
      mcpRateLimitPerMinute: data.mcpRateLimitPerMinute || 60,
      syncEngineEnabled: data.syncEngineEnabled ?? false,
      syncEngineResources: data.syncEngineResources || '',
      finopsCostDisplayEnabled: data.finopsCostDisplayEnabled ?? true,
      enableVersionCheck: data.enableVersionCheck ?? true,
      loginPrompt: data.loginPrompt || '',
      siteTitle: data.siteTitle || '',
      siteLogo: data.siteLogo || '',
      passwordExpireDays: data.passwordExpireDays ?? 0,
      passwordMinLength: data.passwordMinLength ?? 8,
      passwordRequireUppercase: data.passwordRequireUppercase ?? false,
      passwordRequireLowercase: data.passwordRequireLowercase ?? false,
      passwordRequireDigit: data.passwordRequireDigit ?? false,
      passwordRequireSpecial: data.passwordRequireSpecial ?? false,
      passwordHistoryCount: data.passwordHistoryCount ?? 0,
    })
  }, [data])

  const mutation = useMutation({
    mutationFn: (payload: GeneralSettingUpdateRequest) =>
      updateGeneralSetting(payload),
    onSuccess: (_, payload) => {
      queryClient.invalidateQueries({
        predicate: (query) =>
          query.queryKey[0] === 'general-setting' ||
          query.queryKey[0] === 'ai-status' ||
          query.queryKey[0] === 'bootstrap',
      })
      if (payload.pluginCatalogUrl !== data?.pluginCatalogUrl) {
        queryClient.invalidateQueries({ queryKey: ['plugins', 'catalog'] })
        queryClient.invalidateQueries({ queryKey: ['plugins', 'readme'] })
      }
      toast.success(
        t('generalManagement.messages.updated', 'General settings updated')
      )
    },
    onError: (error) => {
      toast.error(translateError(error, t))
    },
  })

  const handleSave = () => {
    const defaultModel =
      formData.aiProvider === 'anthropic'
        ? DEFAULT_ANTHROPIC_MODEL
        : DEFAULT_MODEL

    if (!isAIManaged && formData.aiAgentEnabled && !formData.aiModel.trim()) {
      toast.error(
        t('generalManagement.errors.modelRequired', 'Model is required')
      )
      return
    }
    if (
      !isAIManaged &&
      formData.aiAgentEnabled &&
      !formData.aiApiKey.trim() &&
      !formData.aiApiKeyConfigured
    ) {
      toast.error(
        t(
          'generalManagement.errors.apiKeyRequired',
          'API Key is required when AI Agent is enabled'
        )
      )
      return
    }
    if (formData.kubectlEnabled && !formData.kubectlImage.trim()) {
      toast.error(
        t(
          'generalManagement.errors.kubectlImageRequired',
          'Kubectl image is required when kubectl is enabled'
        )
      )
      return
    }
    if (
      formData.kubectlEnabled &&
      formData.kubectlPermissionMode === 'custom' &&
      !formData.kubectlClusterRole.trim()
    ) {
      toast.error(
        t(
          'generalManagement.errors.kubectlClusterRoleRequired',
          'A ClusterRole is required in custom permission mode'
        )
      )
      return
    }
    if (!formData.nodeTerminalImage.trim()) {
      toast.error(
        t(
          'generalManagement.errors.nodeTerminalImageRequired',
          'Node terminal image is required'
        )
      )
      return
    }

    const payload: GeneralSettingUpdateRequest = {
      kubectlEnabled: formData.kubectlEnabled,
      kubectlImage: formData.kubectlImage.trim() || DEFAULT_KUBECTL_IMAGE,
      kubectlPermissionMode: formData.kubectlPermissionMode,
      kubectlClusterRole: formData.kubectlClusterRole.trim(),
      nodeTerminalEnabled: formData.nodeTerminalEnabled,
      nodeTerminalImage:
        formData.nodeTerminalImage.trim() || DEFAULT_NODE_TERMINAL_IMAGE,
      clusterAgentImage:
        formData.clusterAgentImage.trim() || DEFAULT_CLUSTER_AGENT_IMAGE,
      pluginCatalogUrl: formData.pluginCatalogUrl.trim(),
      mcpEnabled: formData.mcpEnabled,
      webhookChangePlanMode: formData.webhookChangePlanMode,
      mcpRateLimitPerMinute:
        formData.mcpRateLimitPerMinute > 0
          ? formData.mcpRateLimitPerMinute
          : 60,
      syncEngineEnabled: formData.syncEngineEnabled,
      syncEngineResources: formData.syncEngineResources.trim(),
      finopsCostDisplayEnabled: formData.finopsCostDisplayEnabled,
      enableVersionCheck: formData.enableVersionCheck,
      loginPrompt: formData.loginPrompt.trim(),
      siteTitle: formData.siteTitle.trim(),
      siteLogo: formData.siteLogo.trim(),
      passwordExpireDays: Math.max(0, formData.passwordExpireDays || 0),
      passwordMinLength: Math.max(4, formData.passwordMinLength || 8),
      passwordRequireUppercase: formData.passwordRequireUppercase,
      passwordRequireLowercase: formData.passwordRequireLowercase,
      passwordRequireDigit: formData.passwordRequireDigit,
      passwordRequireSpecial: formData.passwordRequireSpecial,
      passwordHistoryCount: Math.max(0, formData.passwordHistoryCount || 0),
    }
    if (!isAllowedImageRegistriesManaged) {
      payload.allowedImageRegistries = formData.allowedImageRegistries
        .split(/[\n,]+/)
        .map((entry) => entry.trim())
        .filter(Boolean)
    }
    if (!isAIManaged) {
      payload.aiAgentEnabled = formData.aiAgentEnabled
      payload.aiProvider = formData.aiProvider
      payload.aiModel = formData.aiModel.trim() || defaultModel
      payload.aiBaseUrl = formData.aiBaseUrl.trim()
      payload.aiMaxTokens = formData.aiMaxTokens || 16384
      payload.aiChangePlanMode = formData.aiChangePlanMode
      if (formData.aiApiKey.trim()) {
        payload.aiApiKey = formData.aiApiKey.trim()
      }
    }

    mutation.mutate(payload)
  }

  if (isLoading && !data) {
    return (
      <div className="flex items-center justify-center py-8">
        <div className="text-muted-foreground">
          {t('common.messages.loading', 'Loading...')}
        </div>
      </div>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <IconSettings className="h-5 w-5" />
          {t('generalManagement.title', 'General')}
        </CardTitle>
      </CardHeader>

      <CardContent className="space-y-4">
        <AiAgentSection
          formData={formData}
          setFormData={setFormData}
          isAIManaged={isAIManaged}
        />
        <WebhookSection formData={formData} setFormData={setFormData} />
        <KubectlSection formData={formData} setFormData={setFormData} />
        <NodeTerminalSection formData={formData} setFormData={setFormData} />
        <McpSection formData={formData} setFormData={setFormData} />
        <SyncEngineSection formData={formData} setFormData={setFormData} />
        <ClusterAgentSection formData={formData} setFormData={setFormData} />
        <PluginCatalogSection formData={formData} setFormData={setFormData} />
        <AllowedImageRegistriesSection
          formData={formData}
          setFormData={setFormData}
          isAllowedImageRegistriesManaged={isAllowedImageRegistriesManaged}
        />
        <RuntimeSection formData={formData} setFormData={setFormData} />
        <FinOpsDisplaySection formData={formData} setFormData={setFormData} />
        <BrandingSection formData={formData} setFormData={setFormData} />
        <LoginPromptSection formData={formData} setFormData={setFormData} />
        <PasswordPolicySection formData={formData} setFormData={setFormData} />

        <div className="flex justify-end">
          <Button onClick={handleSave} disabled={mutation.isPending}>
            {t('common.actions.save', 'Save')}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}
