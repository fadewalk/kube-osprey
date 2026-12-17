import { lazy } from 'react'
import { definePlugin } from '@kite-dev/plugin-sdk'

import { label, translations } from './src/i18n'

const KarmadaPage = lazy(() => import('./src/pages/karmada'))

export default definePlugin({
  i18n: translations,
  routes: [
    {
      id: 'karmada',
      path: '',
      title: label('navigation.karmada'),
      element: <KarmadaPage />,
    },
  ],
  menus: [
    {
      id: 'karmada',
      parent: 'core:application',
      label: label('navigation.karmada'),
      route: 'karmada',
      icon: 'IconTopologyBus',
      order: 41,
    },
  ],
})