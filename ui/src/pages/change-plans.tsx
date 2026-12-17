import { useEffect, useMemo, useState } from 'react'
import {
  IconAlertTriangle,
  IconArrowBackUp,
  IconCircleCheck,
  IconCircleX,
  IconClock,
  IconCpu,
  IconFlask,
  IconRefresh,
} from '@tabler/icons-react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'

import {
  approveChangePlan,
  ChangePlan,
  ChangePlanStep,
  getChangePlan,
  listChangePlans,
  parseBlastRadius,
  parseStepImpact,
  rejectChangePlan,
  rollbackChangePlan,
} from '@/lib/api/changeplans'
import { MonacoDiffEditor } from '@/lib/monaco-loader'
import { translateError } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useAppearance } from '@/components/appearance-provider'

const STATUS_FILTERS = [
  'PENDING',
  'APPROVED',
  'APPLIED',
  'FAILED',
  'REJECTED',
  'EXPIRED',
  'CREATED',
] as const

const PLAN_STATUS_STYLE: Record<string, string> = {
  PENDING: 'bg-amber-500/15 text-amber-600 dark:text-amber-400',
  APPROVED: 'bg-blue-500/15 text-blue-600 dark:text-blue-400',
  APPLYING: 'bg-blue-500/15 text-blue-600 dark:text-blue-400',
  APPLIED: 'bg-green-500/15 text-green-600 dark:text-green-400',
  FAILED: 'bg-red-500/15 text-red-600 dark:text-red-400',
  REJECTED: 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400',
  EXPIRED: 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400',
  CREATED: 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400',
  ROLLING_BACK: 'bg-blue-500/15 text-blue-600 dark:text-blue-400',
  ROLLED_BACK: 'bg-green-500/15 text-green-600 dark:text-green-400',
  ROLLBACK_FAILED: 'bg-red-500/15 text-red-600 dark:text-red-400',
}

const STEP_STATUS_STYLE: Record<string, string> = {
  APPLIED: 'bg-green-500/15 text-green-600 dark:text-green-400',
  DRY_RUN_OK: 'bg-green-500/15 text-green-600 dark:text-green-400',
  DRY_RUN_FAILED: 'bg-red-500/15 text-red-600 dark:text-red-400',
  FAILED: 'bg-red-500/15 text-red-600 dark:text-red-400',
  SKIPPED: 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400',
  DRY_RUN_UNSUPPORTED: 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400',
  PENDING: 'bg-amber-500/15 text-amber-600 dark:text-amber-400',
  ROLLED_BACK: 'bg-green-500/15 text-green-600 dark:text-green-400',
}

const RISK_LEVEL_STYLE: Record<string, string> = {
  low: 'bg-green-500/15 text-green-600 dark:text-green-400',
  medium: 'bg-amber-500/15 text-amber-600 dark:text-amber-400',
  high: 'bg-orange-500/15 text-orange-600 dark:text-orange-400',
  critical: 'bg-red-500/15 text-red-600 dark:text-red-400',
}

const DESTRUCTIVE_BADGE =
  'bg-red-500/15 text-red-600 dark:text-red-400 border-red-500/40'
const GPU_BADGE =
  'bg-purple-500/15 text-purple-600 dark:text-purple-400 border-purple-500/40'

function DangerBadge({ level }: { level: string }) {
  const { t } = useTranslation()
  const style =
    level === 'HIGH'
      ? 'bg-red-500/15 text-red-600 dark:text-red-400'
      : level === 'MEDIUM'
        ? 'bg-amber-500/15 text-amber-600 dark:text-amber-400'
        : 'bg-zinc-500/15 text-zinc-600 dark:text-zinc-400'
  return (
    <Badge variant="outline" className={style}>
      {t(`changePlans.danger.${level}`, level)}
    </Badge>
  )
}

function StatusBadge({ status }: { status: string }) {
  const style = PLAN_STATUS_STYLE[status] ?? STEP_STATUS_STYLE[status] ?? ''
  return (
    <Badge variant="outline" className={style}>
      {status}
    </Badge>
  )
}

// Blast radius risk levels are finer-grained than danger columns
// (pkg/changeplan: low/medium/high/critical).
function RiskBadge({ level }: { level: string }) {
  const { t } = useTranslation()
  return (
    <Badge variant="outline" className={RISK_LEVEL_STYLE[level] ?? ''}>
      {t(`changePlans.risk.${level}`, level)}
    </Badge>
  )
}

function GpuCountBadge({ count }: { count: number }) {
  const { t } = useTranslation()
  return (
    <Badge variant="outline" className={GPU_BADGE}>
      <IconCpu className="mr-0.5 size-3" />
      {t('changePlans.blastRadius.gpuCount', { count })}
    </Badge>
  )
}

// Compact per-row impact summary for the plan list: risk level, affected GPU
// count and a namespace/node digest derived from blastRadiusJson.
function PlanBlastRadiusBadges({ plan }: { plan: ChangePlan }) {
  const { t } = useTranslation()
  const br = parseBlastRadius(plan.blastRadiusJson)
  if (!br) return null
  const gpu = br.affectedGpuCount ?? 0
  const summary: string[] = []
  const nsCount = br.namespaces?.length ?? 0
  const nodeCount = br.nodes?.length ?? 0
  if (nsCount > 0) {
    summary.push(
      t('changePlans.blastRadius.namespaceSummary', { count: nsCount })
    )
  }
  if (nodeCount > 0) {
    summary.push(t('changePlans.blastRadius.nodeSummary', { count: nodeCount }))
  }
  if (!br.riskLevel && gpu <= 0 && summary.length === 0) return null
  return (
    <div className="mt-1 flex flex-wrap items-center gap-1">
      {br.riskLevel && <RiskBadge level={br.riskLevel} />}
      {gpu > 0 && <GpuCountBadge count={gpu} />}
      {summary.length > 0 && (
        <span className="text-[11px] text-muted-foreground">
          {summary.join(' · ')}
        </span>
      )}
    </div>
  )
}

function ImpactTagRow({ label, items }: { label: string; items?: string[] }) {
  if (!items || items.length === 0) return null
  return (
    <div className="flex flex-wrap items-center gap-1 text-xs">
      <span className="text-muted-foreground">{label}:</span>
      {items.slice(0, 8).map((item) => (
        <Badge
          key={item}
          variant="secondary"
          className="max-w-64 truncate font-mono text-[11px]"
        >
          {item}
        </Badge>
      ))}
      {items.length > 8 && (
        <span className="text-muted-foreground">+{items.length - 8}</span>
      )}
    </div>
  )
}

// Full blast radius assessment rendered at the top of the detail sheet.
function BlastRadiusPanel({ plan }: { plan: ChangePlan }) {
  const { t } = useTranslation()
  const br = parseBlastRadius(plan.blastRadiusJson)
  if (!br) return null
  const gpu = br.affectedGpuCount ?? 0
  const workloads = br.affectedWorkloads ?? 0
  const reasons = br.riskReasons ?? []
  return (
    <div className="space-y-2 rounded-lg border bg-muted/20 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium">
          {t('changePlans.blastRadius.title')}
        </span>
        {br.riskLevel && <RiskBadge level={br.riskLevel} />}
        {br.hasDestructiveStep && (
          <Badge variant="outline" className={DESTRUCTIVE_BADGE}>
            {t('changePlans.blastRadius.destructive')}
          </Badge>
        )}
      </div>
      {(gpu > 0 || workloads > 0) && (
        <div className="flex flex-wrap items-center gap-1.5">
          {gpu > 0 && <GpuCountBadge count={gpu} />}
          {workloads > 0 && (
            <Badge variant="secondary" className="text-[11px]">
              {t('changePlans.blastRadius.workloadCount', { count: workloads })}
            </Badge>
          )}
        </div>
      )}
      <ImpactTagRow
        label={t('changePlans.blastRadius.clusters')}
        items={br.clusters}
      />
      <ImpactTagRow
        label={t('changePlans.blastRadius.namespaces')}
        items={br.namespaces}
      />
      <ImpactTagRow
        label={t('changePlans.blastRadius.nodes')}
        items={br.nodes}
      />
      <ImpactTagRow
        label={t('changePlans.blastRadius.resources')}
        items={br.resources}
      />
      {reasons.length > 0 && (
        <div className="rounded-md border border-amber-500/40 bg-amber-500/5 p-2">
          <p className="flex items-center gap-1 text-xs font-medium text-amber-600 dark:text-amber-400">
            <IconAlertTriangle className="size-3.5" />
            {t('changePlans.blastRadius.riskReasons')}
          </p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs text-amber-600 dark:text-amber-400">
            {reasons.map((reason, i) => (
              <li key={i}>{reason}</li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

// Per-step impact digest parsed from the step's affectedJson.
function StepImpactSummary({ step }: { step: ChangePlanStep }) {
  const { t } = useTranslation()
  const impact = parseStepImpact(step.affectedJson)
  if (!impact) return null
  const stats: string[] = []
  if ((impact.replicas ?? 0) > 0) {
    stats.push(t('changePlans.stepImpact.replicas', { count: impact.replicas }))
  }
  if ((impact.pods ?? 0) > 0) {
    stats.push(t('changePlans.stepImpact.pods', { count: impact.pods }))
  }
  if ((impact.gpuRequests ?? 0) > 0) {
    stats.push(
      t('changePlans.stepImpact.gpuRequests', { count: impact.gpuRequests })
    )
  }
  const reasons = impact.riskReasons ?? []
  if (
    !impact.riskLevel &&
    !impact.destructive &&
    stats.length === 0 &&
    reasons.length === 0
  ) {
    return null
  }
  return (
    <div className="space-y-1 px-3 pb-2">
      <div className="flex flex-wrap items-center gap-1.5">
        {impact.riskLevel && <RiskBadge level={impact.riskLevel} />}
        {impact.destructive && (
          <Badge variant="outline" className={DESTRUCTIVE_BADGE}>
            {t('changePlans.stepImpact.destructive')}
          </Badge>
        )}
        {stats.map((stat, i) => (
          <Badge key={i} variant="secondary" className="text-[11px]">
            {stat}
          </Badge>
        ))}
      </div>
      {reasons.length > 0 && (
        <ul className="list-disc space-y-0.5 pl-4 text-xs text-amber-600 dark:text-amber-400">
          {reasons.map((reason, i) => (
            <li key={i}>{reason}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

// Step targets are only fully derivable from argsJson (Namespace/Resource
// columns stay empty until apply), so parse the mutation arguments: k8s tools
// carry kind/name/namespace, the helm tool carries namespace/release.
function stepTargetKeys(plan: ChangePlan): string[] {
  const keys: string[] = []
  for (const step of plan.steps ?? []) {
    let target = ''
    try {
      const args = JSON.parse(step.argsJson || '{}')
      const kind = typeof args.kind === 'string' ? args.kind : ''
      const name = typeof args.name === 'string' ? args.name : ''
      const release = typeof args.release === 'string' ? args.release : ''
      const ns = typeof args.namespace === 'string' ? args.namespace : ''
      if (name) target = `${kind}/${name}`
      else if (release) target = `helm/${release}`
      if (target) keys.push(`${step.cluster}|${ns}|${target}`)
    } catch {
      // Unparseable args: skip this step for conflict purposes.
    }
  }
  return keys
}

function detectConflicts(plans: ChangePlan[]): Set<number> {
  const owner = new Map<string, number[]>()
  const ids = plans
    .filter((p) => p.status === 'PENDING')
    .map((p) => ({ id: p.id, keys: stepTargetKeys(p) }))
    .filter((p) => p.keys.length > 0)
  for (const { id, keys } of ids) {
    for (const key of keys) {
      const list = owner.get(key)
      if (list) {
        if (list[list.length - 1] !== id) list.push(id)
      } else {
        owner.set(key, [id])
      }
    }
  }
  const conflicting = new Set<number>()
  for (const list of owner.values()) {
    if (list.length > 1) list.forEach((id) => conflicting.add(id))
  }
  return conflicting
}

function StepDiff({ step, theme }: { step: ChangePlanStep; theme: string }) {
  const { t } = useTranslation()
  const pretty = (raw: string, fallback: string) => {
    if (!raw) return fallback
    try {
      return JSON.stringify(JSON.parse(raw), null, 2)
    } catch {
      return raw
    }
  }
  const original = pretty(step.beforeJson, '')
  const modified = pretty(step.afterJson, '')

  if (!step.dryRunSupported) {
    return (
      <div className="rounded-md border bg-muted/40 p-3 text-sm text-muted-foreground">
        {t(
          'changePlans.detail.noDryRun',
          'This operation has no server-side dry-run; only the current object snapshot is recorded.'
        )}
        {original && (
          <pre className="mt-2 max-h-48 overflow-auto rounded bg-background p-2 font-mono text-xs">
            {original}
          </pre>
        )}
      </div>
    )
  }
  if (step.dryRunStatus === 'DRY_RUN_FAILED') {
    return (
      <div className="rounded-md border border-red-500/40 bg-red-500/5 p-3 text-sm text-red-600 dark:text-red-400">
        {step.dryRunResponse || step.errorMessage}
      </div>
    )
  }
  if (!original && !modified) {
    return null
  }
  return (
    <MonacoDiffEditor
      key={`step-${step.id}-${theme}`}
      height={260}
      language="json"
      theme={theme}
      original={original || t('changePlans.detail.notExists', '(not present)')}
      modified={modified || t('changePlans.detail.deleted', '(deleted)')}
      options={{
        readOnly: true,
        minimap: { enabled: false },
        scrollBeyondLastLine: false,
        renderSideBySide: true,
        fontSize: 12,
      }}
    />
  )
}

function PlanDetail({
  planId,
  canApprove,
  onActionDone,
}: {
  planId: number
  canApprove: boolean
  onActionDone: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { actualTheme } = useAppearance()
  const theme = actualTheme === 'dark' ? 'vs-dark' : 'vs'
  const [openStep, setOpenStep] = useState<number | null>(null)

  const { data: plan, isLoading } = useQuery({
    queryKey: ['change-plans', planId],
    queryFn: () => getChangePlan(planId),
    enabled: planId > 0,
  })

  const act = useMutation({
    mutationFn: async (action: 'approve' | 'reject' | 'rollback') => {
      if (action === 'approve') {
        await approveChangePlan(planId)
      } else if (action === 'reject') {
        await rejectChangePlan(planId)
      } else {
        await rollbackChangePlan(planId)
      }
    },
    onSuccess: (_, action) => {
      const key =
        action === 'approve'
          ? 'approved'
          : action === 'reject'
            ? 'rejected'
            : 'rolledBack'
      toast.success(t(`changePlans.messages.${key}`))
      queryClient.invalidateQueries({ queryKey: ['change-plans'] })
      onActionDone()
    },
    onError: (error) => {
      toast.error(translateError(error, t))
    },
  })

  if (isLoading || !plan) {
    return <div className="p-4 text-sm text-muted-foreground">Loading...</div>
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <StatusBadge status={plan.status} />
        <DangerBadge level={plan.dangerLevel} />
        <span className="text-muted-foreground">
          {t('changePlans.detail.creator', { name: plan.username })}
        </span>
        {plan.approverName && (
          <span className="text-muted-foreground">
            {t('changePlans.detail.approver', { name: plan.approverName })}
          </span>
        )}
        {plan.expiresAt && plan.status === 'PENDING' && (
          <span className="text-muted-foreground">
            {t('changePlans.detail.expires', {
              time: new Date(plan.expiresAt).toLocaleString(),
            })}
          </span>
        )}
      </div>

      <BlastRadiusPanel plan={plan} />

      {plan.description && (
        <p className="rounded-md border bg-muted/40 p-3 text-sm">
          {plan.description}
        </p>
      )}

      {plan.status === 'PENDING' && canApprove && (
        <div className="flex gap-2">
          <Button
            onClick={() => act.mutate('approve')}
            disabled={act.isPending}
            className="gap-1"
          >
            <IconCircleCheck className="size-4" />
            {t('changePlans.actions.approve')}
          </Button>
          <Button
            variant="destructive"
            onClick={() => act.mutate('reject')}
            disabled={act.isPending}
            className="gap-1"
          >
            <IconCircleX className="size-4" />
            {t('changePlans.actions.reject')}
          </Button>
        </div>
      )}

      {plan.status === 'APPLIED' && canApprove && (
        <div className="flex gap-2">
          <Button
            variant="outline"
            onClick={() => act.mutate('rollback')}
            disabled={act.isPending}
            className="gap-1"
          >
            <IconArrowBackUp className="size-4" />
            {t('changePlans.actions.rollback')}
          </Button>
        </div>
      )}

      <div className="space-y-2">
        {plan.steps.map((step) => (
          <Collapsible
            key={step.id}
            open={openStep === step.id}
            onOpenChange={(open) => setOpenStep(open ? step.id : null)}
          >
            <div className="rounded-lg border">
              <CollapsibleTrigger asChild>
                <button className="flex w-full items-center gap-2 p-3 text-left text-sm hover:bg-muted/40">
                  <span className="font-mono text-xs text-muted-foreground">
                    #{step.seq}
                  </span>
                  <span className="font-medium">{step.toolName}</span>
                  <span className="text-muted-foreground">
                    {step.cluster}
                    {step.namespace ? `/${step.namespace}` : ''}
                    {step.resource ? ` · ${step.resource}` : ''}
                  </span>
                  <span className="ml-auto flex items-center gap-2">
                    <DangerBadge level={step.dangerLevel} />
                    <StatusBadge status={step.status} />
                  </span>
                </button>
              </CollapsibleTrigger>
              {step.description && (
                <p className="px-3 pb-2 text-xs text-muted-foreground">
                  {step.description}
                </p>
              )}
              <StepImpactSummary step={step} />
              <CollapsibleContent>
                <div className="border-t p-3">
                  {step.errorMessage && (
                    <p className="mb-2 text-sm text-red-600 dark:text-red-400">
                      {step.errorMessage}
                    </p>
                  )}
                  {step.applyResponse && (
                    <p className="mb-2 font-mono text-xs text-muted-foreground">
                      {step.applyResponse}
                    </p>
                  )}
                  <StepDiff step={step} theme={theme} />
                </div>
              </CollapsibleContent>
            </div>
          </Collapsible>
        ))}
      </div>
    </div>
  )
}

export function ChangePlansPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [searchParams, setSearchParams] = useSearchParams()
  const [statusFilter, setStatusFilter] = useState<string>('PENDING')
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [bulkBusy, setBulkBusy] = useState(false)

  // Deep link: ?planId=<id> opens the detail sheet directly; closing the
  // sheet drops the parameter so the URL does not keep reopening it.
  const rawPlanId = searchParams.get('planId')
  const planIdFromUrl = useMemo(() => {
    if (!rawPlanId) return null
    const parsed = Number.parseInt(rawPlanId, 10)
    return Number.isInteger(parsed) && parsed > 0 ? parsed : null
  }, [rawPlanId])

  useEffect(() => {
    if (planIdFromUrl !== null) {
      setSelectedId(planIdFromUrl)
    }
  }, [planIdFromUrl])

  const closeDetail = () => {
    setSelectedId(null)
    if (searchParams.has('planId')) {
      const next = new URLSearchParams(searchParams)
      next.delete('planId')
      setSearchParams(next, { replace: true })
    }
  }

  const { data, isLoading, refetch } = useQuery({
    queryKey: ['change-plans', 'list', statusFilter],
    queryFn: () =>
      listChangePlans(statusFilter === 'ALL' ? undefined : statusFilter),
    refetchInterval: 15000,
  })

  const plans = useMemo(() => data?.plans ?? [], [data])
  const canApprove = data?.canApprove ?? false
  const conflicting = useMemo(() => detectConflicts(plans), [plans])

  const pendingPlans = useMemo(
    () => plans.filter((p) => p.status === 'PENDING'),
    [plans]
  )
  const pendingCount = pendingPlans.length
  // Selection only makes sense for approvers on pending plans.
  const selectable = useMemo(
    () => (canApprove ? pendingPlans : []),
    [canApprove, pendingPlans]
  )

  // Prune stale ids when the list refreshes (approved elsewhere, expired).
  useEffect(() => {
    const valid = new Set(selectable.map((p) => p.id))
    const stale = [...selected].filter((id) => !valid.has(id))
    if (stale.length > 0) {
      setSelected((current) => {
        const next = new Set(current)
        stale.forEach((id) => next.delete(id))
        return next
      })
    }
  }, [selectable, selected])

  const allSelected =
    selectable.length > 0 && selectable.every((p) => selected.has(p.id))
  const selectedConflicting = [...selected].filter((id) =>
    conflicting.has(id)
  ).length

  const toggleSelect = (id: number) => {
    setSelected((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const bulkReview = useMutation({
    mutationFn: async (action: 'approve' | 'reject') => {
      const ids = [...selected]
      const results = await Promise.allSettled(
        ids.map((id) =>
          action === 'approve' ? approveChangePlan(id) : rejectChangePlan(id)
        )
      )
      const ok = results.filter((r) => r.status === 'fulfilled').length
      return { ok, fail: results.length - ok }
    },
    onSuccess: ({ ok, fail }, action) => {
      const key = action === 'approve' ? 'batchApproved' : 'batchRejected'
      toast.success(t(`changePlans.messages.${key}`, { ok, fail }))
      if (fail > 0) {
        toast.error(t('changePlans.messages.batchFailHint', { count: fail }))
      }
      setSelected(new Set())
      queryClient.invalidateQueries({ queryKey: ['change-plans'] })
    },
    onError: (error) => {
      toast.error(translateError(error, t))
    },
    onSettled: () => setBulkBusy(false),
  })

  return (
    <div className="space-y-4 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h1 className="text-lg font-bold">
            {t('changePlans.title', 'Change Plans')}
          </h1>
          {statusFilter === 'PENDING' && pendingCount > 0 && (
            <Badge variant="outline" className="bg-amber-500/15 text-amber-600">
              {pendingCount}
            </Badge>
          )}
        </div>
        <div className="flex items-center gap-2">
          <Select value={statusFilter} onValueChange={setStatusFilter}>
            <SelectTrigger className="w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="ALL">{t('changePlans.filter.all')}</SelectItem>
              {STATUS_FILTERS.map((status) => (
                <SelectItem key={status} value={status}>
                  {status}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button variant="outline" size="icon" onClick={() => refetch()}>
            <IconRefresh className="size-4" />
          </Button>
        </div>
      </div>

      {selected.size > 0 && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border bg-muted/40 p-3">
          <span className="text-sm font-medium">
            {t('changePlans.batch.selected', { count: selected.size })}
          </span>
          {selectedConflicting > 0 && (
            <Badge
              variant="outline"
              className="bg-orange-500/15 text-orange-600 dark:text-orange-400"
            >
              {t('changePlans.batch.conflict', { count: selectedConflicting })}
            </Badge>
          )}
          <div className="ml-auto flex items-center gap-2">
            <Button
              size="sm"
              onClick={() => bulkReview.mutate('approve')}
              disabled={bulkBusy}
              className="gap-1"
            >
              <IconCircleCheck className="size-4" />
              {t('changePlans.batch.approve')}
            </Button>
            <Button
              size="sm"
              variant="destructive"
              onClick={() => bulkReview.mutate('reject')}
              disabled={bulkBusy}
              className="gap-1"
            >
              <IconCircleX className="size-4" />
              {t('changePlans.batch.reject')}
            </Button>
          </div>
        </div>
      )}

      <div className="rounded-lg border">
        <Table>
          <TableHeader>
            <TableRow>
              {canApprove && (
                <TableHead className="w-10">
                  <Checkbox
                    checked={
                      selectable.length > 0
                        ? allSelected
                          ? true
                          : selected.size > 0
                            ? 'indeterminate'
                            : false
                        : false
                    }
                    onCheckedChange={(checked) => {
                      setSelected(
                        checked
                          ? new Set(selectable.map((p) => p.id))
                          : new Set()
                      )
                    }}
                    aria-label={t('changePlans.batch.selectAll')}
                  />
                </TableHead>
              )}
              <TableHead>{t('changePlans.table.plan')}</TableHead>
              <TableHead>{t('changePlans.table.creator')}</TableHead>
              <TableHead>{t('changePlans.table.danger')}</TableHead>
              <TableHead>{t('changePlans.table.steps')}</TableHead>
              <TableHead>{t('changePlans.table.status')}</TableHead>
              <TableHead>{t('changePlans.table.updated')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {isLoading && (
              <TableRow>
                <TableCell
                  colSpan={canApprove ? 7 : 6}
                  className="text-center text-muted-foreground"
                >
                  Loading...
                </TableCell>
              </TableRow>
            )}
            {!isLoading && plans.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={canApprove ? 7 : 6}
                  className="text-center text-muted-foreground"
                >
                  <div className="flex flex-col items-center gap-2 py-6">
                    <IconClock className="size-6 text-muted-foreground" />
                    {t('changePlans.table.empty', 'No change plans')}
                  </div>
                </TableCell>
              </TableRow>
            )}
            {plans.map((plan: ChangePlan) => {
              const selectableRow = canApprove && plan.status === 'PENDING'
              const isConflicting = conflicting.has(plan.id)
              return (
                <TableRow
                  key={plan.id}
                  className="cursor-pointer"
                  onClick={() => setSelectedId(plan.id)}
                >
                  {canApprove && (
                    <TableCell onClick={(e) => e.stopPropagation()}>
                      {selectableRow && (
                        <Checkbox
                          checked={selected.has(plan.id)}
                          onCheckedChange={() => toggleSelect(plan.id)}
                          aria-label={t('changePlans.batch.selectRow', {
                            id: plan.id,
                          })}
                        />
                      )}
                    </TableCell>
                  )}
                  <TableCell className="max-w-72">
                    <div className="flex items-center gap-2">
                      <span className="truncate font-medium">
                        {plan.description || `#${plan.id}`}
                      </span>
                      {isConflicting && (
                        <Badge
                          variant="outline"
                          className="shrink-0 border-orange-500/40 bg-orange-500/15 text-orange-600 dark:text-orange-400"
                        >
                          {t('changePlans.batch.conflictBadge')}
                        </Badge>
                      )}
                    </div>
                    {plan.clientName && (
                      <div className="text-xs text-muted-foreground">
                        {plan.clientName}
                      </div>
                    )}
                  </TableCell>
                  <TableCell>{plan.username}</TableCell>
                  <TableCell>
                    <div className="flex flex-col items-start gap-1">
                      <DangerBadge level={plan.dangerLevel} />
                      <PlanBlastRadiusBadges plan={plan} />
                    </div>
                  </TableCell>
                  <TableCell>{plan.steps?.length ?? 0}</TableCell>
                  <TableCell>
                    <StatusBadge status={plan.status} />
                  </TableCell>
                  <TableCell className="text-xs text-muted-foreground">
                    {new Date(plan.updatedAt).toLocaleString()}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </div>

      <Sheet
        open={selectedId !== null}
        onOpenChange={(open) => !open && closeDetail()}
      >
        <SheetContent className="sm:max-w-3xl sm:!max-w-3xl overflow-y-auto">
          <SheetHeader>
            <SheetTitle className="flex items-center gap-2">
              <IconFlask className="size-4" />
              {t('changePlans.detail.title', { id: selectedId })}
            </SheetTitle>
          </SheetHeader>
          {selectedId !== null && (
            <div className="mt-4">
              <PlanDetail
                planId={selectedId}
                canApprove={canApprove}
                onActionDone={closeDetail}
              />
            </div>
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}
