import { useMemo, useState } from 'react'
import {
  IconAlertTriangle,
  IconChartLine,
  IconRefresh,
} from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Area, AreaChart, CartesianGrid, XAxis, YAxis } from 'recharts'

import {
  DEFAULT_GPU_HISTORY_WINDOW,
  fetchGPUHistory,
  GPU_HISTORY_WINDOWS,
  type GPUHistoryWindow,
  type UsageDataPoint,
} from '@/lib/api/gpu'
import { formatChartXTicks, formatDate } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  ChartConfig,
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import {
  ChartStateWrapper,
  getSeriesStats,
  isSameDay,
  toChartData,
} from '@/components/chart/chart-utils'

const filterButtonTone = (active: boolean) =>
  active
    ? 'border-primary bg-primary/10 text-foreground'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground'

interface MetricDefinition {
  key: 'util' | 'mem' | 'temp' | 'power'
  gradientId: string
  color: string
  percent: boolean
  unit: string
}

const METRICS: MetricDefinition[] = [
  {
    key: 'util',
    gradientId: 'fillGpuHistoryUtil',
    color: 'hsl(220, 70%, 50%)',
    percent: true,
    unit: '%',
  },
  {
    key: 'mem',
    gradientId: 'fillGpuHistoryMem',
    color: 'hsl(142, 65%, 45%)',
    percent: true,
    unit: '%',
  },
  {
    key: 'temp',
    gradientId: 'fillGpuHistoryTemp',
    color: 'hsl(28, 85%, 52%)',
    percent: false,
    unit: '°C',
  },
  {
    key: 'power',
    gradientId: 'fillGpuHistoryPower',
    color: 'hsl(280, 65%, 55%)',
    percent: false,
    unit: 'W',
  },
]

const SERIES_KEYS = {
  util: 'utilSeries',
  mem: 'memPctSeries',
  temp: 'tempSeries',
  power: 'powerSeries',
} as const

function MetricHistoryChart({
  title,
  points,
  metric,
  isLoading,
  syncId,
  emptyMessage,
}: {
  title: string
  points: UsageDataPoint[]
  metric: MetricDefinition
  isLoading: boolean
  syncId: string
  emptyMessage: string
}) {
  const { t } = useTranslation()
  const data = useMemo(
    () =>
      toChartData(points, 'value').map((p) => ({
        ...p,
        value: Math.max(0, Number(p.value)),
      })),
    [points]
  )
  const sameDay = useMemo(() => isSameDay(data), [data])
  const stats = useMemo(() => getSeriesStats(points), [points])
  const chartConfig = useMemo(
    () =>
      ({ value: { label: title, color: metric.color } }) satisfies ChartConfig,
    [title, metric.color]
  )
  const formatValue = (value: number) =>
    metric.percent
      ? `${Number(value).toFixed(0)}%`
      : `${Number(value).toFixed(1)}${metric.unit}`

  const headerRight = stats ? (
    <>
      <span>
        {t('monitoring.current')}:{' '}
        <strong className="text-foreground">
          {formatValue(stats.current)}
        </strong>
      </span>
      <span>
        {t('monitoring.peak')}:{' '}
        <strong className="text-foreground">{formatValue(stats.max)}</strong>
      </span>
    </>
  ) : null

  return (
    <ChartStateWrapper
      title={title}
      headerRight={headerRight}
      isLoading={isLoading}
      isEmpty={data.length === 0}
      emptyMessage={emptyMessage}
    >
      <ChartContainer
        config={chartConfig}
        className="aspect-auto h-[220px] w-full"
      >
        <AreaChart data={data} syncId={syncId} syncMethod="value">
          <defs>
            <linearGradient id={metric.gradientId} x1="0" y1="0" x2="0" y2="1">
              <stop
                offset="5%"
                stopColor="var(--color-value)"
                stopOpacity={0.35}
              />
              <stop
                offset="95%"
                stopColor="var(--color-value)"
                stopOpacity={0.02}
              />
            </linearGradient>
          </defs>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis
            dataKey="timestamp"
            tickLine={false}
            axisLine={false}
            tickMargin={8}
            minTickGap={32}
            allowDataOverflow={true}
            tickFormatter={(value) => formatChartXTicks(value, sameDay)}
          />
          <YAxis
            tickLine={false}
            axisLine={false}
            tickMargin={8}
            width={56}
            domain={metric.percent ? [0, 100] : [0, 'auto']}
            tickFormatter={(value) => formatValue(Number(value))}
          />
          <ChartTooltip
            cursor={{ strokeDasharray: '3 3' }}
            content={
              <ChartTooltipContent
                labelFormatter={(value) => formatDate(value)}
                formatter={(value) => (
                  <span
                    key="val"
                    className="ml-auto pl-3 font-mono font-medium tabular-nums"
                  >
                    {formatValue(Number(value))}
                  </span>
                )}
              />
            }
          />
          <Area
            isAnimationActive={false}
            dataKey="value"
            type="monotone"
            fill={`url(#${metric.gradientId})`}
            stroke="var(--color-value)"
            strokeWidth={2}
            dot={false}
          />
        </AreaChart>
      </ChartContainer>
    </ChartStateWrapper>
  )
}

/**
 * Windowed DCGM trends (SM utilization, framebuffer, temperature, power) for
 * the whole fleet or one node, from GET /gpu/history. Degrades quietly: a
 * cluster without Prometheus/DCGM history renders an explanatory hint instead
 * of an error.
 */
export function GpuHistoryChart({
  cluster,
  node,
  defaultWindow = DEFAULT_GPU_HISTORY_WINDOW,
}: {
  cluster?: string
  node?: string
  defaultWindow?: GPUHistoryWindow
}) {
  const { t } = useTranslation()
  const [window, setWindow] = useState<GPUHistoryWindow>(defaultWindow)

  const historyQuery = useQuery({
    queryKey: ['gpu', 'history', cluster ?? '', window, node ?? ''],
    queryFn: ({ signal }) =>
      fetchGPUHistory(cluster ?? '', window, node, signal),
    enabled: !!cluster,
    refetchInterval: 60_000,
    retry: false,
  })

  if (!cluster) return null

  const series = historyQuery.data
  const error = historyQuery.error
    ? historyQuery.error instanceof Error
      ? historyQuery.error.message
      : String(historyQuery.error)
    : undefined
  const loading = historyQuery.isLoading
  const syncId = node ? `gpu-history-${node}` : 'gpu-history-fleet'

  return (
    <Card>
      <CardHeader className="gap-2 pb-3">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-2 text-sm">
              <IconChartLine className="h-4 w-4 text-muted-foreground" />
              {t('gpu.history.title')}
              {node ? (
                <span className="truncate font-mono text-xs font-normal text-muted-foreground">
                  {node}
                </span>
              ) : null}
            </CardTitle>
            <p className="mt-1 max-w-3xl text-xs text-muted-foreground">
              {t('gpu.history.description')}
            </p>
          </div>
          <div className="flex items-center gap-1">
            <span className="mr-1 text-[11px] text-muted-foreground">
              {t('gpu.history.windowLabel')}
            </span>
            {GPU_HISTORY_WINDOWS.map((value) => (
              <button
                key={value}
                type="button"
                aria-pressed={window === value}
                className={`rounded-md border px-2 py-1 font-mono text-[11px] transition-colors ${filterButtonTone(window === value)}`}
                onClick={() => setWindow(value)}
              >
                {value}
              </button>
            ))}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {error ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2.5 text-xs">
            <span className="flex items-center gap-2">
              <IconAlertTriangle className="h-4 w-4 text-destructive" />
              {t('gpu.history.error', { message: error })}
            </span>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                historyQuery.refetch()
              }}
            >
              <IconRefresh className="h-3.5 w-3.5" />
              {t('gpu.history.retry')}
            </Button>
          </div>
        ) : series && !series.available ? (
          <div className="flex items-start gap-2 rounded-md border bg-muted/20 px-3 py-3 text-xs">
            <IconChartLine className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
            <div className="min-w-0">
              <p className="font-medium text-muted-foreground">
                {t('gpu.history.unavailable.title')}
              </p>
              <p className="mt-0.5 text-muted-foreground">
                {t('gpu.history.unavailable.body')}
              </p>
              {(series.warnings ?? []).length > 0 ? (
                <p
                  className="mt-1 truncate font-mono text-[10px] text-muted-foreground/80"
                  title={(series.warnings ?? []).join('\n')}
                >
                  {(series.warnings ?? [])[0]}
                </p>
              ) : null}
            </div>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
            {METRICS.map((metric) => (
              <MetricHistoryChart
                key={metric.key}
                title={t(`gpu.history.${metric.key}`)}
                points={series?.[SERIES_KEYS[metric.key]] ?? []}
                metric={metric}
                isLoading={loading}
                syncId={syncId}
                emptyMessage={t('gpu.history.noData')}
              />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
