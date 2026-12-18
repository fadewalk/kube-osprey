import { useQuery } from '@tanstack/react-query'

import {
  APIKey,
  AuditLogResponse,
  Cluster,
  FetchUserListResponse,
  OAuthProvider,
  Role,
  UserItem,
} from '@/types/api'

import { apiClient } from '../api-client'
import { fetchAPI } from './shared'

export interface ClusterCreateRequest {
  name: string
  description?: string
  config?: string
  prometheusURL?: string
  alertManagerURL?: string
  inCluster?: boolean
  clusterAgent?: boolean
  clusterAgentPermission?: 'readOnly' | 'operator' | 'admin' | 'custom'
  clusterAgentRole?: string
  isDefault?: boolean
}

export interface ClusterUpdateRequest extends ClusterCreateRequest {
  enabled?: boolean
}

// Get cluster list for management
export const fetchClusterList = (): Promise<Cluster[]> => {
  return fetchAPI<Cluster[]>('/admin/clusters/')
}

export const useClusterList = (options?: {
  staleTime?: number
  refetchInterval?: number | false
}) => {
  return useQuery({
    queryKey: ['cluster-list'],
    queryFn: fetchClusterList,
    staleTime: options?.staleTime ?? 30000, // 30 seconds cache
    refetchInterval: options?.refetchInterval,
  })
}

// Create cluster
export const createCluster = async (
  clusterData: ClusterCreateRequest
): Promise<{
  id: number
  message: string
  clusterAgentServer?: string
  clusterAgentToken?: string
  clusterAgentPublicKey?: string
  clusterAgentManifestURL?: string
}> => {
  return await apiClient.post<{
    id: number
    message: string
    clusterAgentServer?: string
    clusterAgentToken?: string
    clusterAgentPublicKey?: string
    clusterAgentManifestURL?: string
  }>('/admin/clusters/', clusterData)
}

// Update cluster
export const updateCluster = async (
  id: number,
  clusterData: ClusterUpdateRequest
): Promise<{ message: string }> => {
  return await apiClient.put<{ message: string }>(
    `/admin/clusters/${id}`,
    clusterData
  )
}

// Delete cluster
export const deleteCluster = async (
  id: number
): Promise<{ message: string }> => {
  return await apiClient.delete<{ message: string }>(`/admin/clusters/${id}`)
}

export interface ClusterAgentTokenRotationResponse {
  id: number
  message: string
  clusterAgentServer?: string
  clusterAgentToken?: string
  clusterAgentPublicKey?: string
  clusterAgentManifestURL?: string
}

export const rotateClusterAgentToken = async (
  id: number
): Promise<ClusterAgentTokenRotationResponse> => {
  return await apiClient.post<ClusterAgentTokenRotationResponse>(
    `/admin/clusters/${id}/token/rotate`,
    {}
  )
}

export const revokeClusterAgentToken = async (
  id: number
): Promise<{ message: string }> => {
  return await apiClient.post<{ message: string }>(
    `/admin/clusters/${id}/token/revoke`,
    {}
  )
}

// OAuth Provider Management
export interface OAuthProviderCreateRequest {
  name: string
  clientId: string
  clientSecret: string
  authUrl?: string
  tokenUrl?: string
  userInfoUrl?: string
  scopes?: string
  issuer?: string
  usernameClaim?: string
  groupsClaim?: string
  allowedGroups?: string
  enabled?: boolean
}

export interface OAuthProviderUpdateRequest extends Omit<
  OAuthProviderCreateRequest,
  'clientSecret'
> {
  clientSecret?: string // Optional when updating
}

// Get OAuth provider list for management
export const fetchOAuthProviderList = (): Promise<OAuthProvider[]> => {
  return fetchAPI<{ providers: OAuthProvider[] }>(
    '/admin/oauth-providers/'
  ).then((response) => response.providers)
}

export const useOAuthProviderList = (options?: { staleTime?: number }) => {
  return useQuery({
    queryKey: ['oauth-provider-list'],
    queryFn: fetchOAuthProviderList,
    staleTime: options?.staleTime || 30000, // 30 seconds cache
  })
}

// Create OAuth provider
export const createOAuthProvider = async (
  providerData: OAuthProviderCreateRequest
): Promise<{ provider: OAuthProvider }> => {
  return await apiClient.post<{ provider: OAuthProvider }>(
    '/admin/oauth-providers/',
    providerData
  )
}

// Update OAuth provider
export const updateOAuthProvider = async (
  id: number,
  providerData: OAuthProviderUpdateRequest
): Promise<{ provider: OAuthProvider }> => {
  return await apiClient.put<{ provider: OAuthProvider }>(
    `/admin/oauth-providers/${id}`,
    providerData
  )
}

// Delete OAuth provider
export const deleteOAuthProvider = async (
  id: number
): Promise<{ success: boolean; message: string }> => {
  return await apiClient.delete<{ success: boolean; message: string }>(
    `/admin/oauth-providers/${id}`
  )
}

// Get single OAuth provider
export const fetchOAuthProvider = async (
  id: number
): Promise<OAuthProvider> => {
  return fetchAPI<{ provider: OAuthProvider }>(
    `/admin/oauth-providers/${id}`
  ).then((response) => response.provider)
}

// RBAC API
export const fetchRoleList = async (): Promise<Role[]> => {
  return fetchAPI<{ roles: Role[] }>(`/admin/roles/`).then((resp) => resp.roles)
}

export const useRoleList = (options?: { staleTime?: number }) => {
  return useQuery({
    queryKey: ['role-list'],
    queryFn: fetchRoleList,
    staleTime: options?.staleTime || 30000,
  })
}

export const createRole = async (data: Partial<Role>) => {
  return await apiClient.post<{ role: Role }>(`/admin/roles/`, data)
}

export const updateRole = async (id: number, data: Partial<Role>) => {
  return await apiClient.put<{ role: Role }>(`/admin/roles/${id}`, data)
}

export const deleteRole = async (id: number) => {
  return await apiClient.delete<{ success: boolean }>(`/admin/roles/${id}`)
}

export const assignRole = async (
  id: number,
  data: {
    subjectType: 'user' | 'group' | 'apikey'
    subject: string
    expiresAt?: string
  }
) => {
  return await apiClient.post(`/admin/roles/${id}/assign`, data)
}

export const unassignRole = async (
  id: number,
  subjectType: 'user' | 'group',
  subject: string
) => {
  const params = new URLSearchParams({ subjectType, subject })
  return await apiClient.delete(
    `/admin/roles/${id}/assign?${params.toString()}`
  )
}

// User group API
export interface UserGroupMemberItem {
  id: number
  groupId: number
  userId: number
  expiresAt?: string | null
  user: UserItem
}

export interface UserGroupItem {
  id: number
  name: string
  description?: string
  enabled: boolean
  createdAt: string
  members: UserGroupMemberItem[]
}

export const fetchUserGroups = async (): Promise<UserGroupItem[]> => {
  return fetchAPI<{ groups: UserGroupItem[] }>(`/admin/user-groups/`).then(
    (resp) => resp.groups
  )
}

export const useUserGroups = (options?: { staleTime?: number }) => {
  return useQuery({
    queryKey: ['user-groups'],
    queryFn: fetchUserGroups,
    staleTime: options?.staleTime || 10000,
  })
}

export const createUserGroup = async (data: {
  name: string
  description?: string
}) => {
  return await apiClient.post<UserGroupItem>(`/admin/user-groups/`, data)
}

export const updateUserGroup = async (
  id: number,
  data: { description?: string; enabled?: boolean }
) => {
  return await apiClient.put<UserGroupItem>(`/admin/user-groups/${id}`, data)
}

export const deleteUserGroup = async (id: number) => {
  return await apiClient.delete<{ success: boolean }>(
    `/admin/user-groups/${id}`
  )
}

export const addGroupMembers = async (
  id: number,
  data: { userIds: number[]; expiresAt?: string | null }
) => {
  return await apiClient.post<{ added: number }>(
    `/admin/user-groups/${id}/members`,
    data
  )
}

export const removeGroupMember = async (id: number, memberId: number) => {
  return await apiClient.delete<{ success: boolean }>(
    `/admin/user-groups/${id}/members/${memberId}`
  )
}

export const fetchUserList = async (
  page = 1,
  size = 20,
  search = '',
  sortBy = '',
  sortOrder = '',
  role = ''
): Promise<FetchUserListResponse> => {
  const params = new URLSearchParams({
    page: String(page),
    size: String(size),
  })
  if (search) {
    params.set('search', search)
  }
  if (sortBy) {
    params.set('sortBy', sortBy)
  }
  if (sortOrder) {
    params.set('sortOrder', sortOrder)
  }
  if (role) {
    params.set('role', role)
  }
  return fetchAPI<FetchUserListResponse>(`/admin/users/?${params.toString()}`)
}

export const updateUser = async (id: number, data: Partial<UserItem>) => {
  return apiClient.put<{ user: UserItem }>(`/admin/users/${id}`, data)
}

export const deleteUser = async (id: number) => {
  return apiClient.delete<{ success: boolean }>(`/admin/users/${id}`)
}

export const createPasswordUser = async (data: {
  username: string
  name?: string
  password: string
}) => {
  return apiClient.post<{ user: UserItem }>(`/admin/users/`, data)
}

export const resetUserPassword = async (id: number, password: string) => {
  return apiClient.post<{ success: boolean }>(
    `/admin/users/${id}/reset_password`,
    { password }
  )
}

export const setUserEnabled = async (id: number, enabled: boolean) => {
  return apiClient.post<{ success: boolean }>(`/admin/users/${id}/enable`, {
    enabled,
  })
}

export const useUserList = (
  page = 1,
  size = 20,
  search = '',
  sortBy = '',
  sortOrder = '',
  role = ''
) => {
  return useQuery<FetchUserListResponse, Error>({
    queryKey: ['user-list', page, size, search, sortBy, sortOrder, role],
    queryFn: () => fetchUserList(page, size, search, sortBy, sortOrder, role),
    staleTime: 20000,
  })
}

export const fetchAuditLogs = async (
  page = 1,
  size = 20,
  operatorId?: number,
  search?: string,
  operation?: string,
  cluster?: string,
  resourceType?: string,
  resourceName?: string,
  namespace?: string
): Promise<AuditLogResponse> => {
  const params = new URLSearchParams({
    page: String(page),
    size: String(size),
  })
  if (operatorId) {
    params.set('operatorId', String(operatorId))
  }
  if (search) {
    params.set('search', search)
  }
  if (operation) {
    params.set('operation', operation)
  }
  if (cluster) {
    params.set('cluster', cluster)
  }
  if (resourceType) {
    params.set('resourceType', resourceType)
  }
  if (resourceName) {
    params.set('resourceName', resourceName)
  }
  if (namespace) {
    params.set('namespace', namespace)
  }
  return fetchAPI<AuditLogResponse>(`/admin/audit-logs?${params.toString()}`)
}

export const useAuditLogs = (
  page = 1,
  size = 20,
  operatorId?: number,
  search?: string,
  operation?: string,
  cluster?: string,
  resourceType?: string,
  resourceName?: string,
  namespace?: string
) => {
  return useQuery<AuditLogResponse, Error>({
    queryKey: [
      'audit-logs',
      page,
      size,
      operatorId,
      search,
      operation,
      cluster,
      resourceType,
      resourceName,
      namespace,
    ],
    queryFn: () =>
      fetchAuditLogs(
        page,
        size,
        operatorId,
        search,
        operation,
        cluster,
        resourceType,
        resourceName,
        namespace
      ),
    staleTime: 20000,
  })
}
// API Key Management
export interface APIKeyCreateRequest {
  name: string
}

export type KubectlPermissionMode = 'admin' | 'operator' | 'custom'

export interface GeneralSetting {
  aiManaged: boolean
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
  allowedImageRegistriesManaged: boolean
  allowedImageRegistries: string[]
  mcpEnabled: boolean
  mcpRateLimitPerMinute: number
  /** Admin switch for FinOps cost estimates; absent means enabled (true). */
  finopsCostDisplayEnabled?: boolean
  syncEngineEnabled: boolean
  syncEngineResources: string
  enableVersionCheck: boolean
  passwordLoginDisabled: boolean
  enableMFA: boolean
  enablePasskeyLogin: boolean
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
  auditRetentionDays: number
  auditSkippedModules: string
}

export interface GeneralSettingUpdateRequest {
  aiAgentEnabled?: boolean
  aiProvider?: 'openai' | 'anthropic'
  aiModel?: string
  aiApiKey?: string
  aiBaseUrl?: string
  aiMaxTokens?: number
  aiChangePlanMode?: boolean
  webhookChangePlanMode?: boolean
  kubectlEnabled?: boolean
  kubectlImage?: string
  kubectlPermissionMode?: KubectlPermissionMode
  kubectlClusterRole?: string
  nodeTerminalEnabled?: boolean
  nodeTerminalImage?: string
  clusterAgentImage?: string
  pluginCatalogUrl?: string
  allowedImageRegistries?: string[]
  mcpEnabled?: boolean
  mcpRateLimitPerMinute?: number
  finopsCostDisplayEnabled?: boolean
  syncEngineEnabled?: boolean
  syncEngineResources?: string
  enableVersionCheck?: boolean
  passwordLoginDisabled?: boolean
  enableMFA?: boolean
  enablePasskeyLogin?: boolean
  loginPrompt?: string
  siteTitle?: string
  siteLogo?: string
  passwordExpireDays?: number
  passwordMinLength?: number
  passwordRequireUppercase?: boolean
  passwordRequireLowercase?: boolean
  passwordRequireDigit?: boolean
  passwordRequireSpecial?: boolean
  passwordHistoryCount?: number
  auditRetentionDays?: number
  auditSkippedModules?: string
}

export interface LDAPSetting {
  enabled: boolean
  serverUrl: string
  useStartTLS: boolean
  bindDn: string
  bindPassword: string
  bindPasswordConfigured: boolean
  userBaseDn: string
  userFilter: string
  usernameAttribute: string
  displayNameAttribute: string
  groupBaseDn: string
  groupFilter: string
  groupNameAttribute: string
}

export interface LDAPSettingUpdateRequest {
  enabled: boolean
  serverUrl: string
  useStartTLS: boolean
  bindDn: string
  bindPassword?: string
  userBaseDn: string
  userFilter: string
  usernameAttribute: string
  displayNameAttribute: string
  groupBaseDn: string
  groupFilter: string
  groupNameAttribute: string
}

export const fetchGeneralSetting = async (): Promise<GeneralSetting> => {
  return fetchAPI<GeneralSetting>('/admin/general-setting/')
}

export const useGeneralSetting = (options?: {
  staleTime?: number
  enabled?: boolean
}) => {
  return useQuery({
    queryKey: ['general-setting'],
    queryFn: fetchGeneralSetting,
    enabled: options?.enabled ?? true,
    staleTime: options?.staleTime || 30000,
  })
}

export const updateGeneralSetting = async (
  data: GeneralSettingUpdateRequest
): Promise<GeneralSetting> => {
  return await apiClient.put<GeneralSetting>('/admin/general-setting/', data)
}

export const setGlobalSidebarPreference = async (sidebarPreference: string) => {
  return await apiClient.post<{ success: boolean }>(
    '/admin/sidebar_preference/global',
    {
      sidebar_preference: sidebarPreference,
    }
  )
}

export const clearGlobalSidebarPreference = async () => {
  return await apiClient.delete<{ success: boolean }>(
    '/admin/sidebar_preference/global'
  )
}

export const fetchLDAPSetting = async (): Promise<LDAPSetting> => {
  return fetchAPI<LDAPSetting>('/admin/ldap-setting/')
}

export const useLDAPSetting = (options?: {
  staleTime?: number
  enabled?: boolean
}) => {
  return useQuery({
    queryKey: ['ldap-setting'],
    queryFn: fetchLDAPSetting,
    enabled: options?.enabled ?? true,
    staleTime: options?.staleTime || 30000,
  })
}

export const updateLDAPSetting = async (
  data: LDAPSettingUpdateRequest
): Promise<LDAPSetting> => {
  return await apiClient.put<LDAPSetting>('/admin/ldap-setting/', data)
}

export const fetchAPIKeyList = async (): Promise<APIKey[]> => {
  return fetchAPI<{ apiKeys: APIKey[] }>('/admin/apikeys/').then(
    (response) => response.apiKeys
  )
}

// --- Notification channels ---

export interface NotificationChannel {
  id: number
  name: string
  type: 'dingtalk' | 'wecom' | 'feishu' | 'slack' | 'webhook'
  endpoint: string
  events: string
  enabled: boolean
  lastStatus: string
  lastError: string
  lastSentAt?: string
}

export interface NotificationChannelRequest {
  name: string
  type: string
  endpoint: string
  secret?: string
  events: string
  enabled: boolean
}

export const fetchNotificationChannels = async (): Promise<
  NotificationChannel[]
> => {
  const data = await fetchAPI<{ channels: NotificationChannel[] }>(
    '/admin/notifications/channels'
  )
  return data.channels
}

export const useNotificationChannels = (options?: { enabled?: boolean }) => {
  return useQuery({
    queryKey: ['notification-channels'],
    queryFn: fetchNotificationChannels,
    enabled: options?.enabled ?? true,
  })
}

export const createNotificationChannel = async (
  request: NotificationChannelRequest
): Promise<NotificationChannel> => {
  return await apiClient.post('/admin/notifications/channels', request)
}

export const updateNotificationChannel = async (
  id: number,
  request: NotificationChannelRequest
): Promise<NotificationChannel> => {
  return await apiClient.put(`/admin/notifications/channels/${id}`, request)
}

export const deleteNotificationChannel = async (id: number): Promise<void> => {
  return await apiClient.delete(`/admin/notifications/channels/${id}`)
}

export const testNotificationChannel = async (
  id: number
): Promise<{ message: string }> => {
  return await apiClient.post(`/admin/notifications/channels/${id}/test`)
}

export const useAPIKeyList = (options?: { staleTime?: number }) => {
  return useQuery({
    queryKey: ['apikey-list'],
    queryFn: fetchAPIKeyList,
    staleTime: options?.staleTime || 30000,
  })
}

export const createAPIKey = async (
  data: APIKeyCreateRequest
): Promise<{ apiKey: APIKey }> => {
  return await apiClient.post<{ apiKey: APIKey }>('/admin/apikeys/', data)
}

export const deleteAPIKey = async (
  id: number
): Promise<{ message: string }> => {
  return await apiClient.delete<{ message: string }>(`/admin/apikeys/${id}`)
}

export interface OperationLogEntry {
  id: number
  createdAt: string
  userId: number
  username: string
  module: string
  action: string
  resource: string
  resourceName?: string
  cluster?: string
  method: string
  path: string
  statusCode: number
  durationMs: number
  ip?: string
  body?: string
}

export interface OperationLogResponse {
  data: OperationLogEntry[]
  total: number
}

const fetchOperationLogs = (
  page: number,
  size: number,
  username?: string,
  module?: string,
  cluster?: string,
  method?: string
): Promise<OperationLogResponse> => {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(size),
  })
  if (username) params.set('username', username)
  if (module) params.set('module', module)
  if (cluster) params.set('cluster', cluster)
  if (method) params.set('method', method)
  return fetchAPI<OperationLogResponse>(
    `/admin/operation-logs?${params.toString()}`
  )
}

export const useOperationLogs = (
  page = 1,
  size = 20,
  username?: string,
  module?: string,
  cluster?: string,
  method?: string
) => {
  return useQuery<OperationLogResponse, Error>({
    queryKey: ['operation-logs', page, size, username, module, cluster, method],
    queryFn: () =>
      fetchOperationLogs(
        page,
        size,
        username || undefined,
        module || undefined,
        cluster || undefined,
        method || undefined
      ),
    placeholderData: (prev) => prev,
  })
}

// --- MCP tool-call audit logs ---

export interface MCPAuditLogItem {
  id: number
  createdAt: string
  userId: number
  username: string
  toolName: string
  clusterName: string
  argsSummary: string
  durationMs: number
  success: boolean
  errorMessage: string
}

export interface MCPAuditLogsResponse {
  data: MCPAuditLogItem[]
  total: number
  page: number
  pageSize: number
}

export interface MCPAuditLogsFilters {
  page?: number
  pageSize?: number
  username?: string
  toolName?: string
  clusterName?: string
  success?: boolean
}

// The backend expects the page-size key as "pageSize" (not "size").
export const fetchMCPAuditLogs = async (
  filters: MCPAuditLogsFilters = {}
): Promise<MCPAuditLogsResponse> => {
  const {
    page = 1,
    pageSize = 20,
    username,
    toolName,
    clusterName,
    success,
  } = filters
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize),
  })
  if (username) {
    params.set('username', username)
  }
  if (toolName) {
    params.set('toolName', toolName)
  }
  if (clusterName) {
    params.set('clusterName', clusterName)
  }
  if (success !== undefined) {
    params.set('success', String(success))
  }
  return fetchAPI<MCPAuditLogsResponse>(
    `/admin/mcp-audit-logs?${params.toString()}`
  )
}

export const useMCPAuditLogs = (filters: MCPAuditLogsFilters = {}) => {
  return useQuery<MCPAuditLogsResponse, Error>({
    queryKey: [
      'mcp-audit-logs',
      filters.page ?? 1,
      filters.pageSize ?? 20,
      filters.username,
      filters.toolName,
      filters.clusterName,
      filters.success,
    ],
    queryFn: () => fetchMCPAuditLogs(filters),
    placeholderData: (prev) => prev,
  })
}
