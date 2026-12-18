export const filterButtonTone = (active: boolean) =>
  active
    ? 'border-primary bg-primary/10 text-foreground'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'

export const formatSeconds = (value: number) => `${value.toFixed(1)}s`

export const formatPercent = (value: number) => `${value.toFixed(1)}%`

export const formatMiB = (value: number) =>
  value >= 1024
    ? `${(value / 1024).toFixed(1)} GiB`
    : `${Math.round(value)} MiB`

export const wasteReasonTone = (reason: string) =>
  reason === 'zombie_alloc'
    ? 'border-amber-500/50 text-amber-600'
    : 'border-muted-foreground/40 text-muted-foreground'
