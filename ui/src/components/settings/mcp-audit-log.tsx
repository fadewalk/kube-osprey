import { useMemo, useState } from 'react'
import { IconAlertCircle, IconEye } from '@tabler/icons-react'
import {
  ColumnDef,
  getCoreRowModel,
  PaginationState,
  useReactTable,
} from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'

import {
  useClusterList,
  useMCPAuditLogs,
  type MCPAuditLogItem,
} from '@/lib/api'
import { formatDate } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ResourceTableView } from '@/components/resource-table-view'

type SuccessFilter = 'all' | 'success' | 'failed'

export function MCPAuditLog() {
  const { t } = useTranslation()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [usernameFilter, setUsernameFilter] = useState('')
  const [toolNameFilter, setToolNameFilter] = useState('')
  const [clusterFilter, setClusterFilter] = useState('')
  const [successFilter, setSuccessFilter] = useState<SuccessFilter>('all')
  const [selectedEntry, setSelectedEntry] = useState<MCPAuditLogItem | null>(
    null
  )
  const [dialogView, setDialogView] = useState<'args' | 'error'>('args')

  const { data: clusters = [] } = useClusterList()

  const { data, isLoading, error } = useMCPAuditLogs({
    page: pagination.pageIndex + 1,
    pageSize: pagination.pageSize,
    username: usernameFilter || undefined,
    toolName: toolNameFilter || undefined,
    clusterName: clusterFilter || undefined,
    success: successFilter === 'all' ? undefined : successFilter === 'success',
  })

  const resetPage = () => setPagination((prev) => ({ ...prev, pageIndex: 0 }))

  const columns = useMemo<ColumnDef<MCPAuditLogItem>[]>(
    () => [
      {
        accessorKey: 'createdAt',
        header: t('mcpAuditLog.fields.time', 'Time'),
        cell: ({ getValue }) => (
          <span className="whitespace-nowrap text-xs text-muted-foreground">
            {formatDate(String(getValue() || ''))}
          </span>
        ),
      },
      {
        accessorKey: 'username',
        header: t('mcpAuditLog.fields.user', 'User'),
        cell: ({ getValue }) => (
          <span className="font-medium">{String(getValue() || '-')}</span>
        ),
      },
      {
        accessorKey: 'toolName',
        header: t('mcpAuditLog.fields.tool', 'Tool'),
        cell: ({ getValue }) => (
          <span className="font-mono text-xs">{String(getValue() || '-')}</span>
        ),
      },
      {
        accessorKey: 'clusterName',
        header: t('mcpAuditLog.fields.cluster', 'Cluster'),
        cell: ({ getValue }) => (
          <span className="font-mono text-xs text-muted-foreground">
            {String(getValue() || '-')}
          </span>
        ),
      },
      {
        id: 'args',
        header: t('mcpAuditLog.fields.args', 'Arguments'),
        cell: ({ row }) =>
          row.original.argsSummary ? (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setSelectedEntry(row.original)
                setDialogView('args')
              }}
            >
              <IconEye className="h-4 w-4" />
            </Button>
          ) : (
            <span className="text-muted-foreground">-</span>
          ),
      },
      {
        accessorKey: 'durationMs',
        header: t('mcpAuditLog.fields.duration', 'Duration'),
        cell: ({ getValue }) => (
          <span className="whitespace-nowrap text-xs tabular-nums text-muted-foreground">
            {Number(getValue())} ms
          </span>
        ),
      },
      {
        accessorKey: 'success',
        header: t('mcpAuditLog.fields.status', 'Status'),
        cell: ({ row }) => (
          <Badge variant={row.original.success ? 'default' : 'destructive'}>
            {row.original.success
              ? t('mcpAuditLog.values.success', 'Success')
              : t('mcpAuditLog.values.failed', 'Failed')}
          </Badge>
        ),
      },
      {
        id: 'error',
        header: t('mcpAuditLog.fields.error', 'Error'),
        cell: ({ row }) =>
          !row.original.success ? (
            <Button
              variant="ghost"
              size="sm"
              disabled={!row.original.errorMessage}
              onClick={() => {
                setSelectedEntry(row.original)
                setDialogView('error')
              }}
            >
              <IconAlertCircle className="h-4 w-4" />
            </Button>
          ) : (
            <span className="text-muted-foreground">-</span>
          ),
      },
    ],
    [t]
  )

  const table = useReactTable({
    data: data?.data ?? [],
    columns,
    getCoreRowModel: getCoreRowModel(),
    state: { pagination },
    onPaginationChange: setPagination,
    manualPagination: true,
    pageCount: Math.ceil((data?.total ?? 0) / pagination.pageSize) || 0,
  })

  const hasActiveFilters =
    Boolean(usernameFilter) ||
    Boolean(toolNameFilter) ||
    Boolean(clusterFilter) ||
    successFilter !== 'all'

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <CardTitle>
              {t('mcpAuditLog.title', 'MCP Tool Call Audit')}
            </CardTitle>
            <p className="text-sm text-muted-foreground">
              {t(
                'mcpAuditLog.description',
                'Review every MCP tool call made through the AI ops gateway'
              )}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              placeholder={t('mcpAuditLog.filters.username', 'Filter by user')}
              value={usernameFilter}
              onChange={(event) => {
                resetPage()
                setUsernameFilter(event.target.value)
              }}
              className="w-40"
            />
            <Input
              placeholder={t('mcpAuditLog.filters.toolName', 'Tool name')}
              value={toolNameFilter}
              onChange={(event) => {
                resetPage()
                setToolNameFilter(event.target.value)
              }}
              className="w-44"
            />
            <Select
              value={clusterFilter || 'all'}
              onValueChange={(value) => {
                resetPage()
                setClusterFilter(value === 'all' ? '' : value)
              }}
            >
              <SelectTrigger className="w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">
                  {t('mcpAuditLog.filters.allClusters', 'All clusters')}
                </SelectItem>
                {clusters.map((cluster) => (
                  <SelectItem key={cluster.name} value={cluster.name}>
                    {cluster.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select
              value={successFilter}
              onValueChange={(value) => {
                resetPage()
                setSuccessFilter(value as SuccessFilter)
              }}
            >
              <SelectTrigger className="w-36">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">
                  {t('mcpAuditLog.filters.allStatuses', 'All statuses')}
                </SelectItem>
                <SelectItem value="success">
                  {t('mcpAuditLog.values.success', 'Success')}
                </SelectItem>
                <SelectItem value="failed">
                  {t('mcpAuditLog.values.failed', 'Failed')}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </CardHeader>
      <CardContent>
        <ResourceTableView
          table={table}
          columnCount={columns.length}
          isLoading={isLoading}
          data={data?.data}
          allPageSize={data?.total ?? 0}
          emptyState={
            error ? (
              <div className="py-10 text-center text-destructive">
                {error.message}
              </div>
            ) : (
              <div className="py-10 text-center text-muted-foreground">
                {t('mcpAuditLog.empty', 'No MCP tool calls recorded')}
              </div>
            )
          }
          hasActiveFilters={hasActiveFilters}
          filteredRowCount={data?.data.length ?? 0}
          totalRowCount={data?.total ?? 0}
          searchQuery={usernameFilter}
          pagination={pagination}
          setPagination={setPagination}
          maxBodyHeightClassName="max-h-[600px]"
        />
      </CardContent>

      <Dialog
        open={!!selectedEntry}
        onOpenChange={(open) => {
          if (!open) {
            setSelectedEntry(null)
          }
        }}
      >
        <DialogContent className="max-w-xl">
          <DialogHeader>
            <DialogTitle>
              {dialogView === 'args'
                ? t('mcpAuditLog.dialog.argsTitle', 'Tool Arguments')
                : t('mcpAuditLog.dialog.errorTitle', 'Error Details')}
            </DialogTitle>
          </DialogHeader>
          <div className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-3 font-mono text-xs">
            {dialogView === 'args'
              ? selectedEntry?.argsSummary ||
                t('mcpAuditLog.dialog.noArgs', 'No arguments recorded')
              : selectedEntry?.errorMessage ||
                t('mcpAuditLog.dialog.noError', 'No error message')}
          </div>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
