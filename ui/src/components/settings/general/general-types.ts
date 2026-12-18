import type { Dispatch, SetStateAction } from 'react'

import type { KubectlPermissionMode } from '@/lib/api'

export const DEFAULT_MODEL = 'gpt-4o-mini'
export const DEFAULT_ANTHROPIC_MODEL = 'claude-sonnet-5-5'
export const DEFAULT_KUBECTL_IMAGE = 'zzde/kubectl:latest'
export const DEFAULT_NODE_TERMINAL_IMAGE = 'busybox:latest'
export const DEFAULT_CLUSTER_AGENT_IMAGE = 'ghcr.io/fadewalk/kube-osprey:latest'

export interface GeneralSettingsFormData {
  aiAgentEnabled: boolean
  aiProvider: 'openai' | 'anthropic'
  aiModel: string
  aiApiKey: string
  aiApiKeyConfigured: boolean
  aiBaseUrl: string
  aiMaxTokens: number
  aiChangePlanMode: boolean
  webhookChangePlanMode: boolean
  kubectlEnabled: boolean
  kubectlImage: string
  kubectlPermissionMode: KubectlPermissionMode
  kubectlClusterRole: string
  nodeTerminalEnabled: boolean
  nodeTerminalImage: string
  clusterAgentImage: string
  pluginCatalogUrl: string
  allowedImageRegistries: string
  mcpEnabled: boolean
  mcpRateLimitPerMinute: number
  syncEngineEnabled: boolean
  syncEngineResources: string
  finopsCostDisplayEnabled: boolean
  enableVersionCheck: boolean
  loginPrompt: string
  siteTitle: string
  siteLogo: string
  passwordExpireDays: number
  passwordMinLength: number
  passwordRequireUppercase: boolean
  passwordRequireLowercase: boolean
  passwordRequireDigit: boolean
  passwordRequireSpecial: boolean
  passwordHistoryCount: number
}

export interface GeneralSectionProps {
  formData: GeneralSettingsFormData
  setFormData: Dispatch<SetStateAction<GeneralSettingsFormData>>
}
