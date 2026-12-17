import { createBrowserRouter } from 'react-router-dom'

import App, { StandaloneAIChatApp } from './App'
import { InitCheckRoute } from './components/init-check-route'
import { ProtectedRoute } from './components/protected-route'
import { getSubPath } from './lib/subpath'
import { AiSreHome } from './pages/ai-sre-home'
import { AlertCenterPage } from './pages/alert-center-page'
import { ChangePlansPage } from './pages/change-plans'
import { CRListPage } from './pages/cr-list-page'
import { GPUFleetPage } from './pages/gpu-fleet-page'
import { GPUPage } from './pages/gpu-page'
import { HealthDiagnosticsPage } from './pages/health-diagnostics-page'
import { HelmChartDetailPage } from './pages/helm-chart-detail-page'
import { HelmChartListPage } from './pages/helm-chart-list-page'
import { InitializationPage } from './pages/initialization'
import { LogCenterPage } from './pages/log-center-page'
import { LoginPage } from './pages/login'
import { MultiClusterOverviewPage } from './pages/multi-cluster-overview'
import { NamespaceDashboard } from './pages/namespace-dashboard'
import { Overview } from './pages/overview'
import { PluginManagementPage } from './pages/plugins'
import { PrometheusExplorerPage } from './pages/prometheus-explorer-page'
import { ResourceDetail } from './pages/resource-detail'
import { ResourceList } from './pages/resource-list'
import { SettingsPage } from './pages/settings'
import { TopologyPage } from './pages/topology'
import { WorkloadImageManagerPage } from './pages/workload-image-manager-page'
import { PluginPage } from './plugins/plugin-page'

const subPath = getSubPath()

export const router = createBrowserRouter(
  [
    {
      path: '/setup',
      element: <InitializationPage />,
    },
    {
      path: '/login',
      element: (
        <InitCheckRoute allowIncompleteSetup>
          <LoginPage />
        </InitCheckRoute>
      ),
    },
    {
      path: '/ai-chat-box',
      element: (
        <InitCheckRoute>
          <ProtectedRoute>
            <StandaloneAIChatApp />
          </ProtectedRoute>
        </InitCheckRoute>
      ),
    },
    {
      path: '/',
      element: (
        <InitCheckRoute>
          <ProtectedRoute>
            <App />
          </ProtectedRoute>
        </InitCheckRoute>
      ),
      children: [
        {
          index: true,
          element: <AiSreHome />,
        },
        {
          path: 'dashboard',
          element: <AiSreHome />,
        },
        {
          path: 'cluster-overview',
          element: <Overview />,
        },
        {
          path: 'change-plans',
          element: <ChangePlansPage />,
        },
        {
          path: 'topology',
          element: <TopologyPage />,
        },
        {
          path: 'workload-images',
          element: <WorkloadImageManagerPage />,
        },
        {
          path: 'multi-cluster',
          element: <MultiClusterOverviewPage />,
        },
        {
          path: 'plugins',
          element: <PluginManagementPage />,
        },
        {
          path: 'plugins/:pluginId/*',
          element: <PluginPage />,
        },
        {
          path: 'settings',
          element: <SettingsPage />,
        },
        {
          path: 'prometheus',
          element: <PrometheusExplorerPage />,
        },
        {
          path: 'alerts',
          element: <AlertCenterPage />,
        },
        {
          path: 'logs',
          element: <LogCenterPage />,
        },
        {
          path: 'diagnostics',
          element: <HealthDiagnosticsPage />,
        },
        {
          path: 'gpu',
          element: <GPUPage />,
        },
        {
          path: 'gpu-fleet',
          element: <GPUFleetPage />,
        },
        {
          path: 'crds/:crd',
          element: <CRListPage />,
        },
        {
          path: 'charts',
          element: <HelmChartListPage />,
        },
        {
          path: 'charts/:repository/:name',
          element: <HelmChartDetailPage />,
        },
        {
          path: 'crds/:resource/:namespace/:name',
          element: <ResourceDetail />,
        },
        {
          path: 'crds/:resource/:name',
          element: <ResourceDetail />,
        },
        {
          path: 'namespaces/:name',
          element: <NamespaceDashboard />,
        },
        {
          path: ':resource/:name',
          element: <ResourceDetail />,
        },
        {
          path: ':resource',
          element: <ResourceList />,
        },
        {
          path: ':resource/:namespace/:name',
          element: <ResourceDetail />,
        },
      ],
    },
  ],
  {
    basename: subPath,
  }
)
