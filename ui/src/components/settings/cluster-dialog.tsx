import { useState } from 'react'
import { IconEdit, IconInfoCircle, IconServer } from '@tabler/icons-react'
import { useTranslation } from 'react-i18next'

import { Cluster } from '@/types/api'
import type { ClusterCreateRequest } from '@/lib/api'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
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
import { Textarea } from '@/components/ui/textarea'

import { FormField, FormSection, FormToggleRow } from './form-section'

interface ClusterDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  cluster?: Cluster | null
  onSubmit: (clusterData: ClusterCreateRequest) => void
}

function createClusterFormData(cluster?: Cluster | null) {
  return {
    name: cluster?.name || '',
    description: cluster?.description || '',
    config: cluster?.config || '',
    prometheusURL: cluster?.prometheusURL || '',
    alertManagerURL: cluster?.alertManagerURL || '',
    enabled: cluster?.enabled ?? true,
    isDefault: cluster?.isDefault ?? false,
    inCluster: cluster?.inCluster ?? false,
    clusterAgent: cluster?.clusterAgent ?? false,
    clusterAgentPermission: (cluster?.clusterAgentPermission ||
      'readOnly') as NonNullable<
      ClusterCreateRequest['clusterAgentPermission']
    >,
    clusterAgentRole: cluster?.clusterAgentRole || '',
  }
}

export function ClusterDialog({
  open,
  onOpenChange,
  cluster,
  onSubmit,
}: ClusterDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open ? (
        <ClusterDialogContent
          key={cluster?.id ?? 'new'}
          cluster={cluster}
          onOpenChange={onOpenChange}
          onSubmit={onSubmit}
        />
      ) : null}
    </Dialog>
  )
}

function ClusterDialogContent({
  cluster,
  onOpenChange,
  onSubmit,
}: Omit<ClusterDialogProps, 'open'>) {
  const { t } = useTranslation()
  const isEditMode = !!cluster

  const [formData, setFormData] = useState(() => createClusterFormData(cluster))

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    onSubmit(formData)
  }

  const handleChange = (field: string, value: string | boolean) => {
    setFormData((prev) => ({
      ...prev,
      [field]: value,
    }))
  }

  return (
    <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[640px]">
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          {isEditMode ? (
            <IconEdit className="h-5 w-5" />
          ) : (
            <IconServer className="h-5 w-5" />
          )}
          {isEditMode
            ? t('clusterManagement.dialog.editTitle', 'Edit Cluster')
            : t('clusterManagement.dialog.createTitle', 'Add New Cluster')}
        </DialogTitle>
        <DialogDescription>
          {isEditMode
            ? t(
                'clusterManagement.dialog.editDescription',
                'Adjust connection details, observability endpoints and runtime flags. The cluster name is the stable identifier and cannot be changed.'
              )
            : t(
                'clusterManagement.dialog.createDescription',
                'Register a cluster so KubeOsprey can read its resources and workloads.'
              )}
        </DialogDescription>
      </DialogHeader>

      <div className="flex gap-3 rounded-lg border border-border/60 bg-muted/40 p-3 text-sm leading-relaxed text-muted-foreground">
        <IconInfoCircle className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
        <p>
          {t(
            'clusterManagement.dialog.importNotice',
            'Registering a cluster does not change how it runs: workloads keep operating even when KubeOsprey is offline. Credentials stay server-side and are never rendered back to the browser.'
          )}
        </p>
      </div>

      <form onSubmit={handleSubmit} className="space-y-6">
        <FormSection
          title={t(
            'clusterManagement.dialog.sections.basic',
            'Basic information'
          )}
          description={t(
            'clusterManagement.dialog.sections.basicHint',
            'Used across the sidebar, API and CLI. Keep it short and stable.'
          )}
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField
              label={t('clusterManagement.dialog.name', 'Cluster Name')}
              htmlFor="cluster-name"
              required={!isEditMode}
              description={
                isEditMode
                  ? t(
                      'clusterManagement.dialog.nameReadonly',
                      'The identifier is fixed once the cluster is created.'
                    )
                  : undefined
              }
            >
              <Input
                id="cluster-name"
                value={formData.name}
                onChange={(e) => handleChange('name', e.target.value)}
                placeholder={t(
                  'clusterManagement.dialog.namePlaceholder',
                  'e.g., production, staging'
                )}
                disabled={isEditMode}
                required={!isEditMode}
              />
            </FormField>

            {!isEditMode && (
              <FormField
                label={t('clusterManagement.dialog.type', 'Cluster Type')}
                htmlFor="cluster-type"
                description={t(
                  'clusterManagement.dialog.typeHint',
                  'External uses a kubeconfig, in-cluster uses the pod service account, and Cluster Agent connects outbound from the target cluster.'
                )}
              >
                <Select
                  value={
                    formData.clusterAgent
                      ? 'clusterAgent'
                      : formData.inCluster
                        ? 'inCluster'
                        : 'external'
                  }
                  onValueChange={(value) => {
                    setFormData((prev) => ({
                      ...prev,
                      clusterAgent: value === 'clusterAgent',
                      inCluster: value === 'inCluster',
                      config: value === 'external' ? prev.config : '',
                    }))
                  }}
                >
                  <SelectTrigger id="cluster-type">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="external">
                      {t('clusterManagement.type.external', 'External Cluster')}
                    </SelectItem>
                    <SelectItem value="inCluster">
                      {t('clusterManagement.type.inCluster', 'In-Cluster')}
                    </SelectItem>
                    <SelectItem value="clusterAgent">
                      {t(
                        'clusterManagement.type.clusterAgent',
                        'Cluster Agent'
                      )}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </FormField>
            )}
          </div>

          <FormField
            label={t('clusterManagement.dialog.description', 'Description')}
            htmlFor="cluster-description"
          >
            <Textarea
              id="cluster-description"
              value={formData.description}
              onChange={(e) => handleChange('description', e.target.value)}
              placeholder={t(
                'clusterManagement.dialog.descriptionPlaceholder',
                'Brief description of this cluster'
              )}
              rows={2}
            />
          </FormField>
        </FormSection>

        {!formData.clusterAgent && (
          <FormSection
            title={t(
              'clusterManagement.dialog.sections.connection',
              'Connection'
            )}
            description={t(
              'clusterManagement.dialog.sections.connectionHint',
              'How KubeOsprey reaches the API server.'
            )}
          >
            {formData.inCluster ? (
              <div className="bg-muted/40 text-muted-foreground flex items-start gap-2 rounded-lg border p-3 text-sm">
                <IconInfoCircle className="mt-0.5 size-4 shrink-0" />
                <p>
                  {t(
                    'common.messages.inClusterConfiguration',
                    'This cluster uses the in-cluster service account configuration. No additional kubeconfig is required.'
                  )}
                </p>
              </div>
            ) : (
              <FormField
                label={t('clusterManagement.dialog.config', 'Kubeconfig')}
                htmlFor="cluster-config"
                required={!isEditMode}
                description={
                  isEditMode
                    ? t(
                        'common.messages.keepCurrentConfiguration',
                        'Leave empty to keep current configuration'
                      )
                    : t(
                        'clusterManagement.dialog.configHint',
                        'Paste the full kubeconfig. It is stored server-side and never rendered back to the browser.'
                      )
                }
              >
                <Textarea
                  id="cluster-config"
                  value={formData.config}
                  onChange={(e) => handleChange('config', e.target.value)}
                  placeholder={t(
                    'clusterManagement.dialog.configPlaceholder',
                    'Paste your kubeconfig content here...'
                  )}
                  rows={7}
                  className="font-mono text-xs"
                  required={
                    !isEditMode && !formData.inCluster && !formData.clusterAgent
                  }
                />
              </FormField>
            )}
          </FormSection>
        )}

        <FormSection
          title={t(
            'clusterManagement.dialog.sections.observability',
            'Observability'
          )}
          description={t(
            'clusterManagement.dialog.sections.observabilityHint',
            'Optional. Enables metric and alert links from resource views.'
          )}
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <FormField
              label={t(
                'clusterManagement.dialog.prometheusUrl',
                'Prometheus URL'
              )}
              htmlFor="prometheus-url"
            >
              <Input
                id="prometheus-url"
                value={formData.prometheusURL}
                onChange={(e) => handleChange('prometheusURL', e.target.value)}
                placeholder="https://prometheus.example.com"
                type="url"
              />
            </FormField>

            <FormField
              label={t(
                'clusterManagement.dialog.alertManagerUrl',
                'AlertManager URL'
              )}
              htmlFor="alertmanager-url"
            >
              <Input
                id="alertmanager-url"
                value={formData.alertManagerURL}
                onChange={(e) =>
                  handleChange('alertManagerURL', e.target.value)
                }
                placeholder="https://alertmanager.example.com"
                type="url"
              />
            </FormField>
          </div>
        </FormSection>

        <FormSection
          title={t('clusterManagement.dialog.sections.runtime', 'Runtime')}
        >
          <FormToggleRow
            id="cluster-enabled"
            label={t('clusterManagement.dialog.enabled', 'Enable Cluster')}
            description={t(
              'clusterManagement.dialog.enabledHint',
              'Disabled clusters stay configured but stop serving requests.'
            )}
            checked={formData.enabled}
            onCheckedChange={(checked) => handleChange('enabled', checked)}
          />
          <FormToggleRow
            id="cluster-default"
            label={t('clusterManagement.dialog.isDefault', 'Set as Default')}
            description={t(
              'common.messages.defaultClusterDescription',
              'Use this cluster as the default for new operations'
            )}
            checked={formData.isDefault}
            onCheckedChange={(checked) => handleChange('isDefault', checked)}
          />
        </FormSection>

        {formData.clusterAgent && (
          <FormSection
            title={t(
              'clusterManagement.dialog.sections.agent',
              'Cluster Agent'
            )}
            description={t(
              'clusterManagement.dialog.sections.agentHint',
              'The agent runs in the target cluster and dials back over a reverse tunnel, so no inbound firewall rule is needed.'
            )}
          >
            <FormField
              label={t(
                'clusterManagement.dialog.agentPermission',
                'Cluster Agent permission'
              )}
              description={t(
                'clusterManagement.dialog.agentPermissionWarning',
                'The selected Kubernetes permission is embedded in the generated manifest. Review it before applying.'
              )}
            >
              <Select
                value={formData.clusterAgentPermission}
                onValueChange={(value) =>
                  handleChange('clusterAgentPermission', value)
                }
              >
                <SelectTrigger className="max-w-sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="readOnly">
                    {t('clusterManagement.permission.readOnly', 'Read only')}
                  </SelectItem>
                  <SelectItem value="operator">
                    {t('clusterManagement.permission.operator', 'Operator')}
                  </SelectItem>
                  <SelectItem value="admin">
                    {t(
                      'clusterManagement.permission.admin',
                      'Administrator (cluster-admin)'
                    )}
                  </SelectItem>
                  <SelectItem value="custom">
                    {t(
                      'clusterManagement.permission.custom',
                      'Existing ClusterRole'
                    )}
                  </SelectItem>
                </SelectContent>
              </Select>
            </FormField>
            {formData.clusterAgentPermission === 'custom' && (
              <FormField
                label={t(
                  'clusterManagement.dialog.agentRole',
                  'ClusterRole name'
                )}
                htmlFor="cluster-agent-role"
                required
              >
                <Input
                  id="cluster-agent-role"
                  value={formData.clusterAgentRole}
                  onChange={(event) =>
                    handleChange('clusterAgentRole', event.target.value)
                  }
                  placeholder={t(
                    'clusterManagement.dialog.agentRolePlaceholder',
                    'Existing ClusterRole name'
                  )}
                  required
                />
              </FormField>
            )}
          </FormSection>
        )}

        <DialogFooter className="border-t pt-4">
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t('common.actions.cancel', 'Cancel')}
          </Button>
          <Button
            type="submit"
            disabled={
              !formData.name ||
              (!isEditMode &&
                !formData.inCluster &&
                !formData.clusterAgent &&
                !formData.config)
            }
          >
            {isEditMode
              ? t('common.actions.saveChanges', 'Save Changes')
              : t('clusterManagement.actions.add', 'Add Cluster')}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
