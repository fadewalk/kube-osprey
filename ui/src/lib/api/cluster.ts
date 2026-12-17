import { useQuery } from '@tanstack/react-query'

import { Cluster } from '@/types/api'

import { apiClient } from '../api-client'

export const fetchCurrentClusters = async (): Promise<Cluster[]> => {
  const response = await apiClient.request('/clusters')

  if (response.status === 403) {
    const errorData = await response.json().catch(() => ({}))
    const redirectUrl = response.headers.get('Location')
    if (redirectUrl) {
      window.location.href = redirectUrl
    }
    throw new Error(`${errorData.error || response.status}`)
  }

  if (!response.ok) {
    const errorData = await response.json().catch(() => ({}))
    throw new Error(`${errorData.error || response.status}`)
  }

  return response.json()
}

export const useCurrentClusterList = (options?: { enabled?: boolean }) => {
  return useQuery({
    queryKey: ['clusters'],
    queryFn: fetchCurrentClusters,
    enabled: options?.enabled ?? true,
    retry: false,
    staleTime: 5 * 60 * 1000,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}

/**
 * Per-cluster scale summary served by the backend's multi-cluster overview.
 * It lists nodes/pods/namespaces/services in parallel per cluster, so treat it
 * as a periodic snapshot rather than something to poll aggressively.
 */
export interface ClusterCondition {
  /** Always "Ready" today, kept generic for future condition types. */
  type: string
  status: 'True' | 'False' | 'Unknown' | string
  reason: string
  message?: string
  lastTransitionTime: string
}

export interface ClusterOverviewSummary {
  name: string
  status: string
  condition?: ClusterCondition
  error?: string
  version?: string
  totalNodes: number
  readyNodes: number
  totalPods: number
  runningPods: number
  totalNamespaces: number
  totalServices: number
}

export const useClusterOverview = (options?: { enabled?: boolean }) => {
  return useQuery({
    queryKey: ['clusters', 'overview'],
    queryFn: () =>
      apiClient.get<ClusterOverviewSummary[]>('/clusters/overview'),
    enabled: options?.enabled ?? true,
    retry: false,
    // Aggregation fans out to every accessible cluster; keep it lazy.
    staleTime: 30 * 1000,
    refetchInterval: 60 * 1000,
    refetchOnWindowFocus: false,
  })
}

export interface CrossClusterWorkloadCluster {
  cluster: string
  desired: number
  ready: number
  /** healthy | progressing | degraded */
  status: string
}

export interface CrossClusterWorkload {
  kind: string
  namespace: string
  name: string
  totalDesired: number
  totalReady: number
  clusters: CrossClusterWorkloadCluster[]
}

export interface CrossClusterClusterStatus {
  name: string
  error?: string
}

export interface CrossClusterWorkloadsResponse {
  workloads: CrossClusterWorkload[]
  clusters: CrossClusterClusterStatus[]
}

export const useCrossClusterWorkloads = (options?: { enabled?: boolean }) => {
  return useQuery({
    queryKey: ['clusters', 'workloads'],
    queryFn: () =>
      apiClient.get<CrossClusterWorkloadsResponse>('/clusters/workloads'),
    enabled: options?.enabled ?? true,
    retry: false,
    staleTime: 30 * 1000,
    refetchInterval: 60 * 1000,
    refetchOnWindowFocus: false,
  })
}
