import { useQuery } from '@tanstack/react-query'

import { apiClient } from '../api-client'

export interface ChangePlanStep {
  id: number
  planId: number
  seq: number
  toolName: string
  description: string
  cluster: string
  namespace: string
  resource: string
  dangerLevel: 'LOW' | 'MEDIUM' | 'HIGH'
  status: string
  argsJson: string
  /** Structured per-step impact (StepImpact) serialized by the backend. */
  affectedJson?: string
  beforeJson: string
  afterJson: string
  dryRunSupported: boolean
  dryRunStatus: string
  dryRunResponse: string
  applyStatus: string
  applyResponse: string
  errorMessage: string
  appliedAt: string | null
}

export interface ChangePlan {
  id: number
  userId: number
  username: string
  clientName: string
  description: string
  status:
    | 'CREATED'
    | 'PENDING'
    | 'APPROVED'
    | 'APPLYING'
    | 'APPLIED'
    | 'FAILED'
    | 'REJECTED'
    | 'EXPIRED'
    | 'ROLLING_BACK'
    | 'ROLLED_BACK'
    | 'ROLLBACK_FAILED'
  dangerLevel: 'LOW' | 'MEDIUM' | 'HIGH'
  /** Aggregated impact analysis (BlastRadius) serialized by the backend. */
  blastRadiusJson?: string
  approverName: string
  approvedAt: string | null
  expiresAt: string | null
  createdAt: string
  updatedAt: string
  steps: ChangePlanStep[]
}

/** Mirrors pkg/changeplan.BlastRadius (ChangePlan.BlastRadiusJSON). */
export interface BlastRadius {
  clusters?: string[]
  namespaces?: string[]
  resources?: string[]
  nodes?: string[]
  affectedGpuCount?: number
  affectedWorkloads?: number
  riskLevel?: string
  riskReasons?: string[]
  hasDestructiveStep?: boolean
}

/** Mirrors pkg/changeplan.StepImpact (ChangePlanStep.AffectedJSON). */
export interface StepImpact {
  cluster?: string
  namespace?: string
  kind?: string
  name?: string
  node?: string
  resource?: string
  riskLevel?: string
  riskReasons?: string[]
  replicas?: number
  pods?: number
  gpuRequests?: number
  workloads?: string[]
  destructive?: boolean
}

/** Safely parses ChangePlan.blastRadiusJson; returns null when absent/invalid. */
export const parseBlastRadius = (raw?: string): BlastRadius | null => {
  if (!raw) return null
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null
    }
    return parsed as BlastRadius
  } catch {
    return null
  }
}

/** Safely parses ChangePlanStep.affectedJson; returns null when absent/invalid. */
export const parseStepImpact = (raw?: string): StepImpact | null => {
  if (!raw) return null
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null
    }
    return parsed as StepImpact
  } catch {
    return null
  }
}

export interface CreateChangePlanStepInput {
  toolName: string
  description?: string
  args: Record<string, unknown>
}

export interface CreateChangePlanInput {
  description: string
  steps: CreateChangePlanStepInput[]
}

export const createChangePlan = async (
  input: CreateChangePlanInput
): Promise<ChangePlan> => {
  return apiClient.post<ChangePlan>('/change-plans', input)
}

export interface ChangePlanListResponse {
  plans: ChangePlan[]
  canApprove: boolean
}

export const listChangePlans = async (
  status?: string
): Promise<ChangePlanListResponse> => {
  const suffix = status ? `?status=${encodeURIComponent(status)}` : ''
  return apiClient.get<ChangePlanListResponse>(`/change-plans/${suffix}`)
}

export const getChangePlan = async (id: number): Promise<ChangePlan> => {
  return apiClient.get<ChangePlan>(`/change-plans/${id}`)
}

export const approveChangePlan = async (id: number): Promise<void> => {
  await apiClient.post(`/change-plans/${id}/approve`)
}

export const rejectChangePlan = async (id: number): Promise<void> => {
  await apiClient.post(`/change-plans/${id}/reject`)
}

export const rollbackChangePlan = async (id: number): Promise<void> => {
  await apiClient.post(`/change-plans/${id}/rollback`)
}

export const usePendingChangePlanCount = (options?: {
  enabled?: boolean
  refreshInterval?: number
}) => {
  return useQuery({
    queryKey: ['change-plans', 'pending-count'],
    queryFn: async () => {
      const resp = await apiClient.get<{ count: number }>(
        '/change-plans/pending-count'
      )
      return resp.count
    },
    enabled: options?.enabled ?? true,
    refetchInterval: options?.refreshInterval ?? 30000,
  })
}
