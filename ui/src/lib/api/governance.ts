import { apiClient } from '../api-client'

/** Redacted view of the active JWT signing configuration. */
export interface TokenStatus {
  algorithm: string
  secretFingerprint: string
  secretSource: 'database' | 'environment' | 'generated' | 'default'
  secretLength: number
  expirationHours: number
  cookieMaxAgeSeconds: number
  rotatable: boolean
  rotateBlockedBy?: string
}

export interface TokenRotationResult {
  secretFingerprint: string
  rotatedAt: string
  sessionsRevoked: boolean
}

export const fetchTokenStatus = () =>
  apiClient.get<TokenStatus>('/admin/auth-token/')

export const rotateTokenSecret = (confirm: string) =>
  apiClient.post<TokenRotationResult>('/admin/auth-token/rotate', { confirm })

export type LicenseStatus = 'community' | 'active' | 'expiring' | 'expired'

export interface LicenseInfo {
  status: LicenseStatus
  licensee?: string
  issuedAt?: string
  expiresAt?: string
  daysRemaining: number
  maxNodes: number
  features: string[]
  fingerprint?: string
}

export const fetchLicense = () => apiClient.get<LicenseInfo>('/admin/license/')

export const saveLicense = (content: string) =>
  apiClient.put<LicenseInfo>('/admin/license/', { content })

export const removeLicense = () =>
  apiClient.delete<LicenseInfo>('/admin/license/')

export interface NodePoolNode {
  name: string
  ready: boolean
  schedulable: boolean
  roles: string[]
  cpu: string
  memory: string
  podCapacity: string
  kubeletVersion: string
  internalAddress: string
}

export interface NodePool {
  name: string
  nodeCount: number
  readyCount: number
  cpu: string
  memory: string
  podCapacity: string
  versions: string[]
  nodes: NodePoolNode[]
  unassigned: boolean
}

export interface NodePoolList {
  labelKey: string
  pools: NodePool[]
}

export interface NodePoolCandidate {
  name: string
  pool: string
  ready: boolean
  schedulable: boolean
  roles: string[]
}

export const fetchNodePools = () => apiClient.get<NodePoolList>('/node-pools/')

export const fetchNodePoolCandidates = () =>
  apiClient.get<{ labelKey: string; nodes: NodePoolCandidate[] }>(
    '/node-pools/nodes'
  )

export const createNodePool = (name: string, nodes: string[]) =>
  apiClient.post<{ name: string; nodes: string[] }>('/node-pools/', {
    name,
    nodes,
  })

export const updateNodePool = (
  name: string,
  payload: { addNodes?: string[]; removeNodes?: string[] }
) => apiClient.patch<{ name: string }>(`/node-pools/${name}`, payload)

export const deleteNodePool = (name: string) =>
  apiClient.delete<{ name: string; clearedNodes: string[] }>(
    `/node-pools/${name}`
  )
