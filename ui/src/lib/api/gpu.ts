import type { UsageDataPoint } from '@/types/api'

import { apiClient } from '../api-client'
import type { CreateChangePlanStepInput } from './changeplans'

export type { UsageDataPoint }

// Mirrors pkg/prometheus.GPUDCGMCardMetric: numeric fields default to 0 when
// the series is missing; hasUtilAvg separates "no data" from a true 0%.
export interface GPUDCGMCardMetric {
  node: string
  gpu: string
  uuid?: string
  device?: string
  model?: string
  pod?: string
  namespace?: string
  utilInstant: number
  utilAvg: number
  hasUtilAvg: boolean
  memUsedMiB: number
  memFreeMiB: number
  memTotalMiB: number
  tempCelsius: number
  powerWatts: number
  xidErrors: number
}

/** Mirrors pkg/prometheus.GPUWasteCandidate. */
export interface GPUWasteCandidate {
  card: GPUDCGMCardMetric
  reason: 'fully_idle' | 'zombie_alloc' | string
  detail: string
  recommendation: string
}

/** Mirrors pkg/gpu.WorkloadRef. */
export interface FinOpsWorkloadRef {
  kind: string
  name: string
  namespace: string
  group?: string
  chain?: string[]
}

/** Mirrors pkg/gpu.GPUSkewPod: a pod holding several cards but driving some. */
export interface GPUSkewPod {
  namespace: string
  pod: string
  node?: string
  requestedGpus: number
  cardUtilsAvg: number[]
  busyCards: number
  idleCards: number
  detail?: string
  workload?: FinOpsWorkloadRef
}

/** Mirrors pkg/prometheus.InferenceServiceMetric (vLLM/SGLang serving). */
export interface InferenceServiceMetric {
  namespace?: string
  pod?: string
  model?: string
  engine?: string
  runningRequests: number
  waitingRequests: number
  kvCacheUsagePct: number
  promptThroughputTps: number
  generationThroughputTps: number
  ttftSeconds: number
  hasTTFT: boolean
  tpotSeconds: number
  hasTPOT: boolean
}

/** Mirrors pkg/gpu.NamespaceGPUAllocation (static, always populated). */
export interface NamespaceGPUAllocation {
  namespace: string
  requestedGpus: number
  pods: number
  sharePct: number
  nodes?: string[]
  models?: string[]
}

/** Mirrors pkg/gpu.FinOpsSummary; idle/zombie/skew are 0 without DCGM. */
export interface FinOpsSummary {
  totalAllocatable: number
  totalRequested: number
  requestedPct: number
  idleCandidateGpus: number
  zombieAllocGpus: number
  skewPods: number
}

/** Mirrors pkg/gpu.FinOpsReport (GET /gpu/finops). */
export interface FinOpsReport {
  cluster?: string
  generatedAt: string
  window: string
  utilThresholdPct: number
  summary: FinOpsSummary
  namespaces: NamespaceGPUAllocation[]
  dcgmAvailable: boolean
  degradedReason?: string
  wasteCandidates: GPUWasteCandidate[]
  skewPods: GPUSkewPod[]
  inferenceServices: InferenceServiceMetric[]
  notes?: string[]
}

// Mirrors pkg/gpu.StartupStage / StartupBreakdown.
export interface StartupStage {
  name:
    | 'scheduling_wait'
    | 'image_pull'
    | 'init_container'
    | 'model_load'
    | 'container_start'
    | string
  seconds: number
  ongoing?: boolean
  detail?: string
}

export interface StartupBreakdown {
  totalSeconds: number
  dominant?: string
  stages: StartupStage[]
}

// Mirrors pkg/gpu.SuggestedPlanStep / SuggestedChangePlan: tool names and args
// are submittable to POST /change-plans verbatim.
export interface SuggestedPlanStep {
  toolName: string
  description?: string
  args: Record<string, string>
}

export interface SuggestedChangePlan {
  title: string
  summary?: string
  steps: SuggestedPlanStep[]
}

// Windows the FinOps tab offers; the backend whitelist is wider (5m..7d).
export const FINOPS_WINDOWS = ['15m', '1h', '6h', '24h'] as const
export type FinOpsWindow = (typeof FINOPS_WINDOWS)[number]

/** Mirrors pkg/gpu.CardTelemetry: one card's live DCGM snapshot. Zero values
 * mean the underlying series was absent; live distinguishes a matched card
 * from a missing one. */
export interface CardTelemetry {
  utilPct: number
  memUsedMiB: number
  memTotalMiB: number
  tempCelsius: number
  powerWatts: number
  xidErrors: number
  live: boolean
}

/** Mirrors pkg/gpu.NodeTelemetrySummary: live card readings for a node. */
export interface NodeTelemetrySummary {
  avgUtilPct: number
  maxTempCelsius: number
  totalPowerWatts: number
  memUsedMiB: number
  memTotalMiB: number
  live: boolean
}

/** Mirrors pkg/gpu.MIGProfileSummary: one nvidia.com/mig-* resource quota. */
export interface MIGProfileSummary {
  profile: string
  capacity: number
  allocated: number
  available: number
}

/** Mirrors pkg/gpu.CardOwner: the workload holding a card. */
export interface CardOwner {
  namespace: string
  pod: string
  container?: string
  phase?: string
  vgpu?: boolean
  workload?: FinOpsWorkloadRef
}

/** Mirrors pkg/gpu.Card: one accelerator slot — a whole GPU or a MIG slice. */
export interface Card {
  index: number
  uuid?: string
  model?: string
  vendor: string
  migProfile?: string
  owner?: CardOwner
  owners?: CardOwner[]
  shared?: boolean
  attribution?: 'uuid' | 'inferred'
  telemetry?: CardTelemetry
}

/** Mirrors pkg/gpu.HealthCondition (NVSentinel / node-problem-detector). */
export interface HealthCondition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
  problem?: boolean
}

/** Mirrors pkg/gpu.NodeTaint. */
export interface NodeTaint {
  key: string
  value?: string
  effect: string
}

/** Mirrors pkg/gpu.NodeGPU (GET /gpu/nodes). */
export interface NodeGPU {
  name: string
  ready: boolean
  schedulable: boolean
  vendor: string
  model?: string
  driverVersion?: string
  cudaVersion?: string
  migEnabled: boolean
  capacity: number
  allocatable: number
  allocated: number
  free: number
  cards: Card[]
  health?: HealthCondition[]
  taints?: NodeTaint[]
  migProfiles?: MIGProfileSummary[]
  quarantined: boolean
  telemetrySummary?: NodeTelemetrySummary
}

/**
 * Every workload holding a card. Owner only keeps the first occupant for
 * backward compatibility, so shared cards (vGPU / HAMi) must read Owners.
 */
export const cardOwners = (card: Card): CardOwner[] =>
  card.owners && card.owners.length > 0
    ? card.owners
    : card.owner
      ? [card.owner]
      : []

/**
 * Prefers the orchestration object over the pod, because that is the name
 * people use when they talk about a run: "PyTorchJob/train-resnet" beats one
 * of its forty replicas.
 */
export const gpuWorkloadLabel = (owner?: CardOwner): string => {
  if (owner?.workload) return `${owner.workload.kind}/${owner.workload.name}`
  if (owner) return `${owner.namespace}/${owner.pod}`
  return ''
}

export const DEFAULT_FINOPS_WINDOW: FinOpsWindow = '1h'
export const DEFAULT_FINOPS_UTIL_THRESHOLD = 15

/** Builds the query string for /gpu/finops, skipping absent parameters. */
export const finOpsQueryParams = (
  window?: string,
  utilThreshold?: number
): string => {
  const params = new URLSearchParams()
  if (window) params.set('window', window)
  if (
    typeof utilThreshold === 'number' &&
    Number.isFinite(utilThreshold) &&
    utilThreshold >= 0 &&
    utilThreshold <= 100
  ) {
    params.set('utilThreshold', String(utilThreshold))
  }
  const query = params.toString()
  return query ? `?${query}` : ''
}

/**
 * Fetches the GPU FinOps report. The cluster travels in the X-Cluster header
 * set by apiClient (same as /gpu/overview and /gpu/diagnosis), so `cluster`
 * only guards that a cluster is selected.
 */
export const fetchGPUFinOps = async (
  cluster: string,
  window?: string,
  utilThreshold?: number,
  signal?: AbortSignal
): Promise<FinOpsReport> => {
  if (!cluster) {
    throw new Error('a cluster must be selected')
  }
  return apiClient.get<FinOpsReport>(
    `/gpu/finops${finOpsQueryParams(window, utilThreshold)}`,
    { signal }
  )
}

/**
 * Converts suggested-plan steps into change-plan steps, injecting the viewed
 * cluster into each step's args. pkg/changeplan.AppendStep resolves the target
 * cluster from args.cluster and would otherwise fall back to the default
 * cluster, which may differ from the one being diagnosed.
 */
export const withClusterArg = (
  steps: SuggestedPlanStep[],
  cluster?: string
): CreateChangePlanStepInput[] =>
  steps.map((step) => ({
    toolName: step.toolName,
    description: step.description,
    args: { ...(step.args ?? {}), ...(cluster ? { cluster } : {}) },
  }))

// The backend ?window= whitelist (pkg/prometheus resolveGPUWindow): windows
// outside it are rejected with 400, so the client drops them up front.
const GPU_WINDOW_WHITELIST = new Set([
  '5m',
  '15m',
  '30m',
  '1h',
  '3h',
  '6h',
  '12h',
  '24h',
  '2d',
  '7d',
])

// Windows the trends view offers; the backend whitelist is wider (5m..7d).
export const GPU_HISTORY_WINDOWS = ['15m', '1h', '6h', '24h', '7d'] as const
export type GPUHistoryWindow = (typeof GPU_HISTORY_WINDOWS)[number]

export const DEFAULT_GPU_HISTORY_WINDOW: GPUHistoryWindow = '1h'

/** Mirrors pkg/prometheus.GPUHistorySeries (GET /gpu/history). Every series is
 * best-effort: a metric the cluster does not expose comes back empty, and
 * available is false when none of them has points. */
export interface GPUHistorySeries {
  available: boolean
  window: string
  node?: string
  utilSeries: UsageDataPoint[]
  memPctSeries: UsageDataPoint[]
  tempSeries: UsageDataPoint[]
  powerSeries: UsageDataPoint[]
  warnings?: string[]
}

/** Builds the query string for /gpu/history, dropping off-whitelist windows. */
export const gpuHistoryQueryParams = (
  window?: string,
  node?: string
): string => {
  const params = new URLSearchParams()
  if (window && GPU_WINDOW_WHITELIST.has(window)) params.set('window', window)
  if (node) params.set('node', node)
  const query = params.toString()
  return query ? `?${query}` : ''
}

/**
 * Fetches DCGM history for the whole fleet or one node. The cluster travels in
 * the X-Cluster header set by apiClient, same as /gpu/finops; `cluster` only
 * guards that a cluster is selected.
 */
export const fetchGPUHistory = async (
  cluster: string,
  window?: string,
  node?: string,
  signal?: AbortSignal
): Promise<GPUHistorySeries> => {
  if (!cluster) {
    throw new Error('a cluster must be selected')
  }
  return apiClient.get<GPUHistorySeries>(
    `/gpu/history${gpuHistoryQueryParams(window, node)}`,
    { signal }
  )
}

/** Filters narrowing GET /gpu/nodes against the cached cluster snapshot. */
export interface GPUNodesFilters {
  node?: string
  namespace?: string
  pod?: string
}

/** Builds the query string for /gpu/nodes, skipping absent filters. */
export const gpuNodesQueryParams = (filters?: GPUNodesFilters): string => {
  const params = new URLSearchParams()
  if (filters?.node) params.set('node', filters.node)
  if (filters?.namespace) params.set('namespace', filters.namespace)
  if (filters?.pod) params.set('pod', filters.pod)
  const query = params.toString()
  return query ? `?${query}` : ''
}

/**
 * Fetches the GPU node view, optionally narrowed server-side. The Pod/Node
 * detail embeds pass filters so they never pull the whole fleet, and the
 * X-Cluster header keeps multi-cluster routing identical to /gpu/finops.
 */
export const fetchGPUNodes = async (
  cluster: string,
  filters?: GPUNodesFilters,
  signal?: AbortSignal
): Promise<NodeGPU[]> => {
  if (!cluster) {
    throw new Error('a cluster must be selected')
  }
  const data = await apiClient.get<{ nodes: NodeGPU[] }>(
    `/gpu/nodes${gpuNodesQueryParams(filters)}`,
    { signal }
  )
  return data.nodes ?? []
}
