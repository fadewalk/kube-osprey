import type { ComponentType, ReactNode } from 'react'
import type { TFunction } from 'i18next'

import { APIKeyManagement } from './apikey-management'
import { AuditLog } from './audit-log'
import { AuditPolicy } from './audit-policy'
import { AuthTokenSettings } from './auth-token'
import { AuthenticationManagement } from './authentication-management'
import { ClusterManagement } from './cluster-management'
import { ConfigBackup } from './config-backup'
import { GeneralManagement } from './general-management'
import { LicenseSettings } from './license'
import { NodePoolsSettings } from './node-pools'
import { NotificationManagement } from './notification-management'
import { RBACManagement } from './rbac-management'
import { TemplateManagement } from './template-management'
import { UserGroupManagement } from './user-group-management'
import { UserManagement } from './user-management'

function AuditManagement() {
  return (
    <div className="space-y-4">
      <AuditPolicy />
      <AuditLog />
    </div>
  )
}

export interface SettingsSectionDefinition {
  value: string
  labelKey: string
  defaultLabel: string
  render: () => ReactNode
}

function createSettingsSectionDefinition(
  value: string,
  labelKey: string,
  defaultLabel: string,
  Component: ComponentType
): SettingsSectionDefinition {
  return {
    value,
    labelKey,
    defaultLabel,
    render: () => <Component />,
  }
}

export const settingsSectionRegistry: SettingsSectionDefinition[] = [
  createSettingsSectionDefinition(
    'general',
    'settings.tabs.general',
    'General',
    GeneralManagement
  ),
  createSettingsSectionDefinition(
    'clusters',
    'settings.tabs.clusters',
    'Cluster',
    ClusterManagement
  ),
  createSettingsSectionDefinition(
    'oauth',
    'settings.tabs.oauth',
    'Authentication',
    AuthenticationManagement
  ),
  createSettingsSectionDefinition(
    'rbac',
    'settings.tabs.rbac',
    'RBAC',
    RBACManagement
  ),
  createSettingsSectionDefinition(
    'users',
    'settings.tabs.users',
    'User',
    UserManagement
  ),
  createSettingsSectionDefinition(
    'groups',
    'settings.tabs.groups',
    'Groups',
    UserGroupManagement
  ),
  createSettingsSectionDefinition(
    'auth-token',
    'settings.tabs.authToken',
    'Signing key',
    AuthTokenSettings
  ),
  createSettingsSectionDefinition(
    'nodepools',
    'settings.tabs.nodePools',
    'Node pools',
    NodePoolsSettings
  ),
  createSettingsSectionDefinition(
    'license',
    'settings.tabs.license',
    'License',
    LicenseSettings
  ),
  createSettingsSectionDefinition(
    'apikeys',
    'settings.tabs.apikeys',
    'API Keys',
    APIKeyManagement
  ),
  createSettingsSectionDefinition(
    'templates',
    'settings.tabs.templates',
    'Templates',
    TemplateManagement
  ),
  createSettingsSectionDefinition(
    'audit',
    'settings.tabs.audit',
    'Audit',
    AuditManagement
  ),
  createSettingsSectionDefinition(
    'backup',
    'settings.tabs.backup',
    'Configuration snapshot',
    ConfigBackup
  ),
  createSettingsSectionDefinition(
    'notifications',
    'settings.tabs.notifications',
    'Notifications',
    NotificationManagement
  ),
]

export function createSettingsTabs(t: TFunction) {
  return settingsSectionRegistry.map((section) => ({
    value: section.value,
    label: t(section.labelKey, section.defaultLabel),
    content: section.render(),
  }))
}
