import { lazy } from 'react'
import { definePlugin } from '@kite-dev/plugin-sdk'

import { label, translations } from './src/i18n'

const GpuPage = lazy(() => import('./src/pages/gpu'))

export default definePlugin({
  i18n: translations,
  routes: [
    {
      id: 'gpu',
      path: '',
      title: label('navigation.gpu'),
      element: <GpuPage />,
    },
  ],
  menus: [
    {
      id: 'gpu',
      parent: 'core:application',
      label: label('navigation.gpu'),
      route: 'gpu',
      icon: 'IconCpu',
      order: 40,
    },
  ],
})