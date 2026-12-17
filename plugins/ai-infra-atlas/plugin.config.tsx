import { lazy } from 'react'
import { definePlugin } from '@kite-dev/plugin-sdk'

import { label, translations } from './src/i18n'

const AIInfraPage = lazy(() => import('./src/pages/ai-infra'))

export default definePlugin({
  i18n: translations,
  routes: [
    {
      id: 'ai-infra',
      path: '',
      title: label('navigation.aiInfra'),
      element: <AIInfraPage />,
    },
  ],
  menus: [
    {
      id: 'ai-infra',
      parent: 'core:application',
      label: label('navigation.aiInfra'),
      route: 'ai-infra',
      icon: 'IconMap',
      order: 41,
    },
  ],
})