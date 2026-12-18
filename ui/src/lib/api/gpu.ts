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

/**
 * Mirrors pkg/gpu.FinOpsWasteItem, which flattens
 * pkg/prometheus.GPUWasteCandidate (card/reason/detail/recommendation) plus
 * the commercial add-ons: the reference-rate cost of holding the card idle
 * for one month and the optional one-click release plan.
 */
export interface GPUWasteCandidate {
  card: GPUDCGMCardMetric
  reason: 'fully_idle' | 'zombie_alloc' | string
  detail: string
  recommendation: string
  estimatedMonthlyWaste: number
  suggestedPlan?: SuggestedChangePlan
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
  /** Prices the idle cards of this pod for one month (0 without DCGM). */
  estimatedMonthlyWaste: number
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
  /** Estimated costs from reference (or overridden) hourly rates. */
  estimatedHourlyCost: number
  estimatedMonthlyCost: number
}

/**
 * Mirrors pkg/gpu.TeamGPUAllocation: one team's GPU footprint aggregated
 * from pod labels (kube-osprey.io/team > team > owner > cost-center >
 * app.kubernetes.io/part-of; "unassigned" collects unlabeled pods).
 */
export interface TeamGPUAllocation {
  team: string
  requestedGpus: number
  pods: number
  sharePct: number
  /** Idle/zombie candidate cards held by the team's pods (0 without DCGM). */
  wasteGpus: number
  namespaces: string[]
  estimatedHourlyCost: number
  estimatedMonthlyCost: number
}

/** Mirrors pkg/gpu.FinOpsSummary; idle/zombie/skew are 0 without DCGM. */
export interface FinOpsSummary {
  totalAllocatable: number
  totalRequested: number
  requestedPct: number
  idleCandidateGpus: number
  zombieAllocGpus: number
  skewPods: number
  /** Currency of every cost field below (USD or CNY). */
  currency: string
  /** User-supplied single-card hourly rate; 0 mixes per-model reference rates. */
  hourlyRate: number
  estimatedHourlyCost: number
  estimatedMonthlyCost: number
  estimatedWastedMonthlyCost: number
}

/** Mirrors pkg/gpu.FinOpsReport (GET /gpu/finops). */
export interface FinOpsReport {
  cluster?: string
  generatedAt: string
  window: string
  utilThresholdPct: number
  summary: FinOpsSummary
  namespaces: NamespaceGPUAllocation[]
  teams: TeamGPUAllocation[]
  dcgmAvailable: boolean
  degradedReason?: string
  /** False when cost display is disabled server-side; the UI hides money fields. */
  costEnabled?: boolean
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

// Currencies the cost estimates support (pkg/gpu normalizeFinOpsCurrency).
export const FINOPS_CURRENCIES = ['USD', 'CNY'] as const
export type FinOpsCurrency = (typeof FINOPS_CURRENCIES)[number]
export const DEFAULT_FINOPS_CURRENCY: FinOpsCurrency = 'USD'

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

/** Canonicalizes ?currency= the same way the backend does (USD default). */
const normalizeFinOpsCurrency = (
  currency?: string
): FinOpsCurrency | undefined => {
  const upper = (currency ?? '').trim().toUpperCase()
  return upper === 'CNY' || upper === 'USD' ? upper : undefined
}

/** Builds the query string for /gpu/finops, skipping absent parameters.
 * hourlyRate 0 (or empty) means "mix per-model reference rates", matching the
 * backend default, so it is never serialized. */
export const finOpsQueryParams = (
  window?: string,
  utilThreshold?: number,
  currency?: string,
  hourlyRate?: number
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
  const normalizedCurrency = normalizeFinOpsCurrency(currency)
  if (normalizedCurrency) params.set('currency', normalizedCurrency)
  if (
    typeof hourlyRate === 'number' &&
    Number.isFinite(hourlyRate) &&
    hourlyRate > 0
  ) {
    params.set('hourlyRate', String(hourlyRate))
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
  currency?: string,
  hourlyRate?: number,
  signal?: AbortSignal
): Promise<FinOpsReport> => {
  if (!cluster) {
    throw new Error('a cluster must be selected')
  }
  return apiClient.get<FinOpsReport>(
    `/gpu/finops${finOpsQueryParams(window, utilThreshold, currency, hourlyRate)}`,
    { signal }
  )
}

/** Options for GET /gpu/finops/export; cluster names the saved file. */
export interface FinOpsExportOptions {
  cluster: string
  window?: string
  utilThreshold?: number
  currency?: string
  hourlyRate?: number
  signal?: AbortSignal
}

/** Builds the query string for /gpu/finops/export including format. */
export const finOpsExportQueryParams = (
  format: 'csv' | 'json',
  window?: string,
  utilThreshold?: number,
  currency?: string,
  hourlyRate?: number
): string => {
  const base = finOpsQueryParams(window, utilThreshold, currency, hourlyRate)
  return `${base ? `${base}&` : '?'}format=${format}`
}

/**
 * Reduces a cluster name to filename-safe characters, mirroring the backend's
 * Content-Disposition filename (pkg/gpu exportFilename).
 */
export const finOpsExportFilename = (cluster: string): string =>
  `gpu-finops-${cluster.replace(/[^a-zA-Z0-9-_.]/g, '_') || 'cluster'}`

/**
 * Downloads the FinOps report from GET /gpu/finops/export as a browser file
 * (gpu-finops-<cluster>.csv|json). Uses apiClient.request so the X-Cluster
 * header and cookie/token credentials travel with the blob fetch.
 */
export const exportGPUFinOps = async (
  format: 'csv' | 'json',
  options: FinOpsExportOptions
): Promise<void> => {
  const { cluster, signal, ...filters } = options
  if (!cluster) {
    throw new Error('a cluster must be selected')
  }
  if (format !== 'csv' && format !== 'json') {
    throw new Error('format must be csv or json')
  }
  const response = await apiClient.request(
    `/gpu/finops/export${finOpsExportQueryParams(
      format,
      filters.window,
      filters.utilThreshold,
      filters.currency,
      filters.hourlyRate
    )}`,
    { signal }
  )
  if (!response.ok) {
    const errorData = (await response.json().catch(() => ({}))) as {
      error?: string
    }
    throw new Error(errorData.error || `HTTP error! status: ${response.status}`)
  }
  const blob = await response.blob()
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${finOpsExportFilename(cluster)}.${format}`
  link.click()
  URL.revokeObjectURL(url)
}

/** Formats a FinOps money field with its currency (e.g. $1,234.50 / ¥9,000).
 * The backend only ever reports USD or CNY; anything else falls back to USD. */
export const formatFinOpsMoney = (value: number, currency: string): string =>
  new Intl.NumberFormat(undefined, {
    style: 'currency',
    currency: currency === 'CNY' ? 'CNY' : 'USD',
    maximumFractionDigits: Math.abs(value) >= 1000 ? 0 : 2,
  }).format(value)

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
