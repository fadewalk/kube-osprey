import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { useResources } from '@/lib/api'

import { WorkloadImageManagerPage } from './workload-image-manager-page'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}))

vi.mock('react-router-dom', () => ({
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

vi.mock('@/components/selector/namespace-selector', () => ({
  NamespaceSelector: () => <div data-testid="namespace-selector" />,
}))

vi.mock('@/lib/api/workload-ops', () => ({
  updateWorkloadImage: vi.fn(),
}))

vi.mock('@/lib/api', () => ({ useResources: vi.fn() }))

const deployments = [
  {
    metadata: { name: 'api', namespace: 'prod' },
    spec: {
      replicas: 3,
      template: {
        spec: {
          containers: [
            { name: 'api', image: 'registry.local:5000/team/api:v1' },
          ],
        },
      },
    },
  },
]

const statefulsets = [
  {
    metadata: { name: 'redis', namespace: 'prod' },
    spec: {
      replicas: 1,
      template: {
        spec: {
          containers: [
            { name: 'redis', image: 'redis' },
            { name: 'exporter', image: 'oliver006/redis_exporter:v1.55.0' },
          ],
        },
      },
    },
  },
]

const daemonsets = [
  {
    metadata: { name: 'agent', namespace: 'kube-system' },
    spec: {
      template: {
        spec: { containers: [{ name: 'agent', image: 'acme/agent:2.4.0' }] },
      },
    },
  },
]

const refetch = vi.fn()

function stubResources(empty = false) {
  vi.mocked(useResources).mockImplementation(((resource: string) => ({
    data: empty
      ? []
      : resource === 'deployments'
        ? deployments
        : resource === 'statefulsets'
          ? statefulsets
          : daemonsets,
    isLoading: false,
    refetch,
  })) as unknown as typeof useResources)
}

describe('WorkloadImageManagerPage', () => {
  it('flattens containers from all three workload kinds into one table', () => {
    stubResources()
    render(<WorkloadImageManagerPage />)

    expect(screen.getAllByText('api').length).toBeGreaterThan(0)
    expect(screen.getAllByText('redis').length).toBeGreaterThan(0)
    expect(screen.getAllByText('agent').length).toBeGreaterThan(0)
    expect(screen.getByText('oliver006/redis_exporter:v1.55.0')).toBeTruthy()
    expect(vi.mocked(useResources)).toHaveBeenCalledWith(
      'deployments',
      undefined,
      {
        refreshInterval: 30000,
      }
    )
    expect(vi.mocked(useResources)).toHaveBeenCalledWith(
      'daemonsets',
      undefined,
      {
        refreshInterval: 30000,
      }
    )
  })

  it('keeps the submit button disabled until a target image differs', () => {
    stubResources()
    render(<WorkloadImageManagerPage />)

    const submit = screen.getByRole('button', {
      name: 'workloadImages.submit.action',
    })
    expect(submit).toHaveProperty('disabled', true)

    const targetInput = screen.getByPlaceholderText(
      'registry.local:5000/team/api:v1'
    )
    fireEvent.change(targetInput, {
      target: { value: 'registry.local:5000/team/api:v2' },
    })

    expect(submit).toHaveProperty('disabled', false)
  })

  it('renders the empty state when no workloads are returned', () => {
    stubResources(true)
    render(<WorkloadImageManagerPage />)

    expect(screen.getByText('workloadImages.empty.title')).toBeTruthy()
  })
})
