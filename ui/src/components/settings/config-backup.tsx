import { useMutation } from '@tanstack/react-query'
import { IconDownload, IconFileTextShield } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { fetchClusterList, fetchRoleList, fetchUserList } from '@/lib/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

interface ConfigSnapshot {
  schemaVersion: 1
  exportedAt: string
  source: 'kube-osprey'
  note: string
  clusters: unknown[]
  users: unknown[]
  roles: unknown[]
}

export function ConfigBackup() {
  const { t } = useTranslation()

  const exportMutation = useMutation({
    mutationFn: async () => {
      const [clusters, usersPage, roles] = await Promise.all([
        fetchClusterList(),
        fetchUserList(1, 1000),
        fetchRoleList(),
      ])
      const snapshot: ConfigSnapshot = {
        schemaVersion: 1,
        exportedAt: new Date().toISOString(),
        source: 'kube-osprey',
        note: 'Secrets (kubeconfig, passwords, tokens) are intentionally excluded.',
        clusters: clusters.map((cluster) => ({
          name: cluster.name,
          description: cluster.description,
          enabled: cluster.enabled,
          isDefault: cluster.isDefault,
          inCluster: cluster.inCluster,
          clusterAgent: cluster.clusterAgent,
          version: cluster.version,
          connected: cluster.connected,
        })),
        users: usersPage.users.map((user) => ({
          username: user.username,
          name: user.name,
          provider: user.provider,
          enabled: user.enabled,
          mfaEnabled: user.mfa_enabled,
          roles: user.roles?.map((role) => role.name) ?? [],
        })),
        roles: roles.map((role) => ({
          name: role.name,
          description: role.description,
        })),
      }
      return snapshot
    },
    onSuccess: (snapshot) => {
      const blob = new Blob([JSON.stringify(snapshot, null, 2)], {
        type: 'application/json',
      })
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = `kube-osprey-snapshot-${new Date()
        .toISOString()
        .slice(0, 10)}.json`
      document.body.appendChild(link)
      link.click()
      link.remove()
      URL.revokeObjectURL(url)
      toast.success(
        t('settings.backup.exported', 'Configuration snapshot exported')
      )
    },
    onError: (error: Error) => {
      toast.error(
        error.message ||
          t('settings.backup.exportFailed', 'Failed to export snapshot')
      )
    },
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <IconFileTextShield className="h-5 w-5" />
          {t('settings.backup.title', 'Configuration snapshot')}
        </CardTitle>
        <p className="text-muted-foreground text-sm">
          {t(
            'settings.backup.description',
            'Export cluster, user and role configuration as a JSON snapshot for auditing or migration. Secrets and credentials are excluded.'
          )}
        </p>
      </CardHeader>
      <CardContent className="space-y-4">
        <ul className="text-muted-foreground space-y-1 text-sm">
          <li>
            {t(
              'settings.backup.includes.clusters',
              'Includes: cluster metadata (name, type, version, flags)'
            )}
          </li>
          <li>
            {t(
              'settings.backup.includes.users',
              'Includes: usernames, providers, enabled state, MFA flag, role names'
            )}
          </li>
          <li>
            {t(
              'settings.backup.includes.roles',
              'Includes: role names and descriptions'
            )}
          </li>
          <li className="text-foreground">
            {t(
              'settings.backup.excludes',
              'Excludes: kubeconfig, passwords, API keys and tokens'
            )}
          </li>
        </ul>
        <div className="flex items-center gap-3">
          <Button
            onClick={() => exportMutation.mutate()}
            disabled={exportMutation.isPending}
            className="gap-2"
          >
            <IconDownload className="h-4 w-4" />
            {exportMutation.isPending
              ? t('settings.backup.exporting', 'Exporting...')
              : t('settings.backup.export', 'Export snapshot')}
          </Button>
          <span className="text-muted-foreground text-xs">
            {t(
              'settings.backup.restoreNote',
              'Restore is not automated: use the snapshot as a reviewed reference when rebuilding a cluster.'
            )}
          </span>
        </div>
      </CardContent>
    </Card>
  )
}
