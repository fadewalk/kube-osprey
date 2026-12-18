import { useAuth } from '@/contexts/auth-context'
import { IconBell, IconKey, IconShieldHalf } from '@tabler/icons-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'

import { fetchAlerts } from '@/lib/api/alertmanager'
import { usePendingChangePlanCount } from '@/lib/api/changeplans'
import { useCluster } from '@/hooks/use-cluster'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

const PASSWORD_EXPIRY_WARN_DAYS = 7

interface NotificationItem {
  key: string
  label: string
  to: string
  tone: 'amber' | 'red'
  count?: number
}

function passwordExpiryDays(expiresAt?: string): number | null {
  if (!expiresAt) return null
  const diffMs = new Date(expiresAt).getTime() - Date.now()
  return Math.ceil(diffMs / 86400000)
}

export function NotificationMenu() {
  const { t } = useTranslation()
  const { user } = useAuth()
  const { currentCluster } = useCluster()
  const { data: pendingPlans } = usePendingChangePlanCount({
    refreshInterval: 60000,
  })
  const alertsQuery = useQuery({
    queryKey: ['header-alerts', currentCluster],
    queryFn: ({ signal }) => fetchAlerts(signal),
    enabled: !!currentCluster,
    refetchInterval: 60000,
    retry: false,
  })

  const items: NotificationItem[] = []
  const expiryDays = passwordExpiryDays(user?.passwordExpiresAt)
  if (expiryDays !== null && expiryDays <= PASSWORD_EXPIRY_WARN_DAYS) {
    items.push({
      key: 'password-expiry',
      label:
        expiryDays <= 0
          ? t('overview.todos.passwordExpired')
          : t('overview.todos.passwordExpiring', { days: expiryDays }),
      to: '/settings',
      tone: 'red',
    })
  }
  if ((pendingPlans ?? 0) > 0) {
    items.push({
      key: 'plans',
      label: t('overview.todos.pendingPlans'),
      count: pendingPlans ?? 0,
      to: '/change-plans',
      tone: 'amber',
    })
  }
  const firingAlerts = alertsQuery.data?.filter(
    (alert) => alert.status?.state === 'active'
  ).length
  if ((firingAlerts ?? 0) > 0) {
    items.push({
      key: 'alerts',
      label: t('overview.todos.firingAlerts'),
      count: firingAlerts ?? 0,
      to: '/alerts',
      tone: 'red',
    })
  }

  const total = items.reduce((sum, item) => sum + (item.count ?? 1), 0)

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className="relative"
          aria-label={t('notificationCenter.open', 'Notifications')}
        >
          <IconBell className="h-5 w-5" />
          {total > 0 && (
            <span className="bg-destructive text-destructive-foreground absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-semibold tabular-nums">
              {total > 99 ? '99+' : total}
            </span>
          )}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-72">
        <DropdownMenuLabel>
          {t('notificationCenter.title', 'Notifications')}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {items.length === 0 ? (
          <p className="text-muted-foreground px-2 py-3 text-sm">
            {t(
              'notificationCenter.empty',
              'Nothing needs your attention right now.'
            )}
          </p>
        ) : (
          items.map((item) => (
            <DropdownMenuItem key={item.key} asChild className="gap-2">
              <Link to={item.to} className="flex w-full items-center gap-2">
                {item.key === 'password-expiry' ? (
                  <IconKey className="text-destructive h-4 w-4 shrink-0" />
                ) : (
                  <IconShieldHalf
                    className={`h-4 w-4 shrink-0 ${
                      item.tone === 'red'
                        ? 'text-destructive'
                        : 'text-amber-500'
                    }`}
                  />
                )}
                <span className="flex-1 text-sm">{item.label}</span>
                {item.count !== undefined && item.count > 0 && (
                  <span
                    className={`text-xs font-semibold tabular-nums ${
                      item.tone === 'red'
                        ? 'text-destructive'
                        : 'text-amber-500'
                    }`}
                  >
                    {item.count}
                  </span>
                )}
              </Link>
            </DropdownMenuItem>
          ))
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/alerts" className="text-muted-foreground w-full text-xs">
            {t('notificationCenter.viewAll', 'View alert center')}
          </Link>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
