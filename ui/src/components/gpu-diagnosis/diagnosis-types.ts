import type { StartupBreakdown, SuggestedChangePlan } from '@/lib/api/gpu'

export interface DiagnosisWorkloadRef {
  kind: string
  name: string
  namespace: string
  group?: string
  chain?: string[]
}

export interface DiagnosisEvidence {
  kind: string
  ref: string
  message?: string
  count?: number
  lastSeen?: string
}

export interface DiagnosisFinding {
  id: string
  severity: 'critical' | 'warning' | 'info'
  category: string
  code: string
  node?: string
  namespace?: string
  pod?: string
  workload?: DiagnosisWorkloadRef
  reason?: string
  evidence?: DiagnosisEvidence[]
  actions?: string[]
  // Causal-engine enrichment (pkg/gpu/causal.go): all omitempty on the wire.
  rootCauseCategory?: string
  xids?: number[]
  advice?: string
  engine?: string
  logsChecked?: boolean
  startup?: StartupBreakdown
  suggestedPlan?: SuggestedChangePlan
}

export interface DiagnosisReport {
  cluster?: string
  generatedAt: string
  summary: {
    critical: number
    warning: number
    info: number
    nodesAffected: number
    workloadsAffected: number
    nodes: number
    healthyNodes: number
    totalGpus: number
    freeGpus: number
  }
  findings: DiagnosisFinding[]
  notes?: string[]
}

export type SeverityFilter = 'all' | 'critical' | 'warning' | 'info'
export type CategoryFilter =
  'all' | 'node' | 'hardware' | 'scheduling' | 'workload'

export const PAGE_SIZE = 20
export const SEVERITIES: SeverityFilter[] = [
  'all',
  'critical',
  'warning',
  'info',
]
export const CATEGORIES: CategoryFilter[] = [
  'all',
  'node',
  'hardware',
  'scheduling',
  'workload',
]

export const severityTone: Record<string, string> = {
  critical: 'border-destructive/40 bg-destructive/5',
  warning: 'border-amber-500/40 bg-amber-500/5',
  info: 'border-border bg-muted/20',
}

export const severityBadge: Record<string, string> = {
  critical: 'border-transparent bg-destructive text-white',
  warning: 'border-amber-500/50 text-amber-600',
  info: '',
}

export const severityStripe: Record<string, string> = {
  critical: 'bg-destructive',
  warning: 'bg-amber-500',
  info: 'bg-muted-foreground/40',
}

export const severityText: Record<string, string> = {
  critical: 'text-destructive',
  warning: 'text-amber-600',
  info: 'text-muted-foreground',
}

// Root-cause categories (pkg/gpu/causal.go RootCause* constants). Tone mirrors
// how actionable the cause is: hardware needs node isolation, CUDA/software
// needs a code fix, the rest are capacity or timing issues.
export const rootCauseTone: Record<string, string> = {
  hardware_fault: 'border-destructive/50 text-destructive',
  software_cuda_error: 'border-blue-500/50 text-blue-600 dark:text-blue-400',
  memory_exhaustion: 'border-amber-500/50 text-amber-600',
  collective_timeout:
    'border-purple-500/50 text-purple-600 dark:text-purple-400',
  inference_capacity: 'border-cyan-500/50 text-cyan-600 dark:text-cyan-400',
  image_pull: 'border-muted-foreground/40 text-muted-foreground',
  scheduling_wait: 'border-muted-foreground/40 text-muted-foreground',
  model_load: 'border-muted-foreground/40 text-muted-foreground',
  unknown_xid: 'border-destructive/50 text-destructive',
}

export const startupStageColors = [
  'bg-slate-400/70',
  'bg-blue-500/70',
  'bg-cyan-500/70',
  'bg-purple-500/70',
  'bg-amber-500/70',
]
