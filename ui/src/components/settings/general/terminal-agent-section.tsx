import { IconLink, IconTerminal2 } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import type { KubectlPermissionMode } from '@/lib/api'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

import {
  DEFAULT_CLUSTER_AGENT_IMAGE,
  DEFAULT_KUBECTL_IMAGE,
  DEFAULT_NODE_TERMINAL_IMAGE,
  type GeneralSectionProps,
} from './general-types'

export function KubectlSection({ formData, setFormData }: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconTerminal2 className="h-4 w-4" />
            {t('generalManagement.kubectl.title', 'Kubectl')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.kubectl.description',
              'Enable kubectl terminal and configure runtime image.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.kubectlEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({ ...prev, kubectlEnabled: checked }))
          }
        />
      </div>

      {formData.kubectlEnabled && (
        <div className="space-y-2 border-t p-3">
          <Label htmlFor="general-kubectl-image">
            {t('generalManagement.kubectl.form.image', 'Image')}
          </Label>
          <Input
            id="general-kubectl-image"
            value={formData.kubectlImage}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                kubectlImage: e.target.value,
              }))
            }
            placeholder={DEFAULT_KUBECTL_IMAGE}
          />

          <div className="space-y-2">
            <Label htmlFor="general-kubectl-permission-mode">
              {t(
                'generalManagement.kubectl.form.permissionMode',
                'Permission mode'
              )}
            </Label>
            <Select
              value={formData.kubectlPermissionMode}
              onValueChange={(value: KubectlPermissionMode) =>
                setFormData((prev) => ({
                  ...prev,
                  kubectlPermissionMode: value,
                }))
              }
            >
              <SelectTrigger id="general-kubectl-permission-mode">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="operator">
                  {t(
                    'generalManagement.kubectl.form.permissionOperator',
                    'Operator (limited permissions)'
                  )}
                </SelectItem>
                <SelectItem value="admin">
                  {t(
                    'generalManagement.kubectl.form.permissionAdmin',
                    'Admin (cluster-admin)'
                  )}
                </SelectItem>
                <SelectItem value="custom">
                  {t(
                    'generalManagement.kubectl.form.permissionCustom',
                    'Custom ClusterRole'
                  )}
                </SelectItem>
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">
              {t(
                'generalManagement.kubectl.form.permissionModeDescription',
                'Each session runs with a temporary ServiceAccount bound to the selected role. Admin grants full cluster-admin access and should only be used for break-glass.'
              )}
            </p>
          </div>

          {formData.kubectlPermissionMode === 'custom' && (
            <div className="space-y-2">
              <Label htmlFor="general-kubectl-cluster-role">
                {t('generalManagement.kubectl.form.clusterRole', 'ClusterRole')}
              </Label>
              <Input
                id="general-kubectl-cluster-role"
                value={formData.kubectlClusterRole}
                onChange={(e) =>
                  setFormData((prev) => ({
                    ...prev,
                    kubectlClusterRole: e.target.value,
                  }))
                }
                placeholder="platform-operator"
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}

export function NodeTerminalSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border">
      <div className="flex items-center justify-between p-3">
        <div className="space-y-1">
          <Label className="flex items-center gap-2 text-sm font-medium">
            <IconTerminal2 className="h-4 w-4" />
            {t('generalManagement.nodeTerminal.title', 'Node Terminal')}
          </Label>
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.nodeTerminal.description',
              'Node terminal grants a privileged host shell and is disabled by default.'
            )}
          </p>
        </div>
        <Switch
          checked={formData.nodeTerminalEnabled}
          onCheckedChange={(checked) =>
            setFormData((prev) => ({
              ...prev,
              nodeTerminalEnabled: checked,
            }))
          }
        />
      </div>

      {formData.nodeTerminalEnabled && (
        <div className="space-y-2 border-t p-3">
          <Label htmlFor="general-node-terminal-image">
            {t('generalManagement.nodeTerminal.form.image', 'Image')}
          </Label>
          <Input
            id="general-node-terminal-image"
            value={formData.nodeTerminalImage}
            onChange={(e) =>
              setFormData((prev) => ({
                ...prev,
                nodeTerminalImage: e.target.value,
              }))
            }
            placeholder={DEFAULT_NODE_TERMINAL_IMAGE}
          />
          <p className="text-xs text-muted-foreground">
            {t(
              'generalManagement.nodeTerminal.form.enabledWarning',
              'Sessions run as a privileged root shell on the node. Only admins can open them; keep this off unless required.'
            )}
          </p>
        </div>
      )}
    </div>
  )
}

export function ClusterAgentSection({
  formData,
  setFormData,
}: GeneralSectionProps) {
  const { t } = useTranslation()

  return (
    <div className="rounded-lg border p-3">
      <div className="space-y-1">
        <Label className="flex items-center gap-2 text-sm font-medium">
          <IconLink className="h-4 w-4" />
          {t('generalManagement.clusterAgent.title', 'Cluster Agent Image')}
        </Label>
        <p className="text-xs text-muted-foreground">
          {t(
            'generalManagement.clusterAgent.description',
            'Container image used when generating the Cluster Agent manifest for Cluster Agent clusters.'
          )}
        </p>
      </div>

      <div className="mt-3 space-y-2">
        <Label htmlFor="general-cluster-agent-image">
          {t('generalManagement.clusterAgent.form.image', 'Image')}
        </Label>
        <Input
          id="general-cluster-agent-image"
          value={formData.clusterAgentImage}
          onChange={(e) =>
            setFormData((prev) => ({
              ...prev,
              clusterAgentImage: e.target.value,
            }))
          }
          placeholder={DEFAULT_CLUSTER_AGENT_IMAGE}
        />
      </div>
    </div>
  )
}
