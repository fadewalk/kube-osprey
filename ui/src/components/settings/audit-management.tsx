import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { AuditLog } from './audit-log'
import { AuditPolicy } from './audit-policy'
import { MCPAuditLog } from './mcp-audit-log'

export function AuditManagement() {
  const { t } = useTranslation()
  const [tab, setTab] = useState('logs')

  return (
    <Tabs value={tab} onValueChange={setTab}>
      <TabsList>
        <TabsTrigger value="logs">
          {t('auditManagement.tabs.auditLog', 'Operations')}
        </TabsTrigger>
        <TabsTrigger value="policy">
          {t('auditManagement.tabs.auditPolicy', 'Audit Policy')}
        </TabsTrigger>
        <TabsTrigger value="mcp">
          {t('auditManagement.tabs.mcpAudit', 'MCP Tool Calls')}
        </TabsTrigger>
      </TabsList>
      <TabsContent value="logs">
        <AuditLog />
      </TabsContent>
      <TabsContent value="policy">
        <AuditPolicy />
      </TabsContent>
      <TabsContent value="mcp">
        <MCPAuditLog />
      </TabsContent>
    </Tabs>
  )
}
