import { afterEach, describe, expect, it, vi } from 'vitest'

import { apiClient } from '../api-client'
import {
  cardOwners,
  exportGPUFinOps,
  finOpsExportFilename,
  finOpsExportQueryParams,
  finOpsQueryParams,
  formatFinOpsMoney,
  gpuHistoryQueryParams,
  gpuNodesQueryParams,
  withClusterArg,
  type Card,
  type CardOwner,
  type SuggestedPlanStep,
} from './gpu'

describe('finOpsQueryParams', () => {
  it('builds window and utilThreshold params', () => {
    expect(finOpsQueryParams('1h', 15)).toBe('?window=1h&utilThreshold=15')
    expect(finOpsQueryParams('24h')).toBe('?window=24h')
    expect(finOpsQueryParams(undefined, 20)).toBe('?utilThreshold=20')
  })

  it('omits empty or out-of-range values', () => {
    expect(finOpsQueryParams()).toBe('')
    expect(finOpsQueryParams('', 15)).toBe('?utilThreshold=15')
    expect(finOpsQueryParams('6h', 101)).toBe('?window=6h')
    expect(finOpsQueryParams('6h', -1)).toBe('?window=6h')
    expect(finOpsQueryParams('6h', Number.NaN)).toBe('?window=6h')
  })

  it('appends currency and a positive hourlyRate override', () => {
    expect(finOpsQueryParams('1h', 15, 'CNY', 2.5)).toBe(
      '?window=1h&utilThreshold=15&currency=CNY&hourlyRate=2.5'
    )
    expect(finOpsQueryParams(undefined, undefined, 'USD')).toBe('?currency=USD')
    expect(finOpsQueryParams(undefined, undefined, undefined, 3)).toBe(
      '?hourlyRate=3'
    )
  })

  it('canonicalizes currency and drops unsupported values', () => {
    expect(finOpsQueryParams(undefined, undefined, 'cny')).toBe('?currency=CNY')
    expect(finOpsQueryParams(undefined, undefined, ' USD ')).toBe(
      '?currency=USD'
    )
    expect(finOpsQueryParams(undefined, undefined, 'EUR')).toBe('')
    expect(finOpsQueryParams(undefined, undefined, '')).toBe('')
  })

  it('omits zero, negative and non-finite hourly rates (auto per-model)', () => {
    expect(finOpsQueryParams(undefined, undefined, undefined, 0)).toBe('')
    expect(finOpsQueryParams(undefined, undefined, undefined, -1)).toBe('')
    expect(finOpsQueryParams(undefined, undefined, undefined, Number.NaN)).toBe(
      ''
    )
    expect(finOpsQueryParams(undefined, undefined, undefined, Infinity)).toBe(
      ''
    )
  })
})

describe('finOpsExportQueryParams', () => {
  it('always carries the format and defaults to csv-style ordering', () => {
    expect(finOpsExportQueryParams('csv')).toBe('?format=csv')
    expect(finOpsExportQueryParams('json')).toBe('?format=json')
  })

  it('reuses the report filters before format', () => {
    expect(finOpsExportQueryParams('csv', '6h', 20, 'CNY', 2.5)).toBe(
      '?window=6h&utilThreshold=20&currency=CNY&hourlyRate=2.5&format=csv'
    )
    expect(finOpsExportQueryParams('json', '1h')).toBe('?window=1h&format=json')
    // Invalid filter values degrade exactly like the report query (the client
    // passes windows through; the backend whitelist rejects them with 400).
    expect(finOpsExportQueryParams('csv', '4h', 101, 'EUR', -5)).toBe(
      '?window=4h&format=csv'
    )
  })
})

describe('finOpsExportFilename', () => {
  it('sanitizes cluster names like the backend Content-Disposition', () => {
    expect(finOpsExportFilename('prod-gpu')).toBe('gpu-finops-prod-gpu')
    expect(finOpsExportFilename('prod.gpu_01')).toBe('gpu-finops-prod.gpu_01')
    expect(finOpsExportFilename('集群/a b')).toBe('gpu-finops-___a_b')
  })

  it('falls back to a generic name only for empty clusters', () => {
    expect(finOpsExportFilename('')).toBe('gpu-finops-cluster')
    expect(finOpsExportFilename('///')).toBe('gpu-finops-___')
  })
})

describe('formatFinOpsMoney', () => {
  it('formats USD and CNY amounts', () => {
    expect(formatFinOpsMoney(1234.5, 'USD')).toMatch(/1,235/)
    expect(formatFinOpsMoney(1234.5, 'CNY')).toMatch(/1,235/)
    expect(formatFinOpsMoney(12.345, 'USD')).toMatch(/12(\.|,)35/)
  })

  it('falls back to USD for unknown currency codes', () => {
    expect(formatFinOpsMoney(12.3, 'XXX')).toBe(formatFinOpsMoney(12.3, 'USD'))
  })
})

describe('exportGPUFinOps', () => {
  const okResponse = () =>
    ({
      ok: true,
      status: 200,
      blob: async () => new Blob(['data']),
      json: async () => ({}),
    }) as unknown as Response

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('downloads the export through apiClient with cluster credentials', async () => {
    const request = vi
      .spyOn(apiClient, 'request')
      .mockResolvedValue(okResponse())
    const createObjectURL = vi
      .spyOn(URL, 'createObjectURL')
      .mockReturnValue('blob:mock')
    const revokeObjectURL = vi.spyOn(URL, 'revokeObjectURL').mockReturnValue()
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {})

    await exportGPUFinOps('csv', {
      cluster: 'prod-gpu',
      window: '6h',
      currency: 'CNY',
      hourlyRate: 2.5,
    })

    expect(request).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[0][0]).toBe(
      '/gpu/finops/export?window=6h&currency=CNY&hourlyRate=2.5&format=csv'
    )
    expect(request.mock.calls[0][1]).toEqual({ signal: undefined })
    expect(createObjectURL).toHaveBeenCalledTimes(1)
    expect(click).toHaveBeenCalledTimes(1)
    const anchor = click.mock.instances[0] as HTMLAnchorElement
    expect(anchor.download).toBe('gpu-finops-prod-gpu.csv')
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock')
  })

  it('requests json format when asked', async () => {
    const request = vi
      .spyOn(apiClient, 'request')
      .mockResolvedValue(okResponse())
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock')
    vi.spyOn(URL, 'revokeObjectURL').mockReturnValue()
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await exportGPUFinOps('json', { cluster: 'dev' })
    expect(request.mock.calls[0][0]).toBe('/gpu/finops/export?format=json')
  })

  it('rejects an unsupported format before any request', async () => {
    const request = vi.spyOn(apiClient, 'request')
    await expect(
      exportGPUFinOps('xml' as 'csv', { cluster: 'dev' })
    ).rejects.toThrow('format must be csv or json')
    expect(request).not.toHaveBeenCalled()
  })

  it('requires a cluster and surfaces backend errors', async () => {
    await expect(exportGPUFinOps('csv', { cluster: '' })).rejects.toThrow(
      'a cluster must be selected'
    )

    const request = vi.spyOn(apiClient, 'request').mockResolvedValue({
      ok: false,
      status: 400,
      blob: async () => new Blob(),
      json: async () => ({ error: 'currency must be USD or CNY' }),
    } as unknown as Response)
    await expect(
      exportGPUFinOps('csv', { cluster: 'dev', currency: 'EUR' })
    ).rejects.toThrow('currency must be USD or CNY')
    expect(request).toHaveBeenCalledTimes(1)
  })
})

describe('gpuHistoryQueryParams', () => {
  it('builds window and node params', () => {
    expect(gpuHistoryQueryParams('1h')).toBe('?window=1h')
    expect(gpuHistoryQueryParams('7d', 'gpu-node-1')).toBe(
      '?window=7d&node=gpu-node-1'
    )
    expect(gpuHistoryQueryParams(undefined, 'gpu-node-1')).toBe(
      '?node=gpu-node-1'
    )
  })

  it('drops windows outside the backend whitelist', () => {
    expect(gpuHistoryQueryParams('4h')).toBe('')
    expect(gpuHistoryQueryParams('1y', 'gpu-node-1')).toBe('?node=gpu-node-1')
    expect(gpuHistoryQueryParams()).toBe('')
  })
})

describe('gpuNodesQueryParams', () => {
  it('builds node, namespace and pod filters in a stable order', () => {
    expect(gpuNodesQueryParams({ node: 'gpu-a' })).toBe('?node=gpu-a')
    expect(gpuNodesQueryParams({ namespace: 'ml', pod: 'trainer-0' })).toBe(
      '?namespace=ml&pod=trainer-0'
    )
    expect(
      gpuNodesQueryParams({ node: 'gpu-a', namespace: 'ml', pod: 'trainer-0' })
    ).toBe('?node=gpu-a&namespace=ml&pod=trainer-0')
  })

  it('skips absent or empty filters', () => {
    expect(gpuNodesQueryParams()).toBe('')
    expect(gpuNodesQueryParams({})).toBe('')
    expect(gpuNodesQueryParams({ node: '', pod: '' })).toBe('')
  })
})

describe('cardOwners', () => {
  const podA: CardOwner = { namespace: 'ml', pod: 'trainer-0' }
  const podB: CardOwner = { namespace: 'serve', pod: 'vllm-0', vgpu: true }

  it('returns empty for an idle card', () => {
    expect(cardOwners({ index: 0, vendor: 'nvidia' })).toEqual([])
  })

  it('falls back to the legacy single owner', () => {
    expect(cardOwners({ index: 0, vendor: 'nvidia', owner: podA })).toEqual([
      podA,
    ])
  })

  it('keeps every shared owner instead of only the first', () => {
    const card: Card = {
      index: 1,
      vendor: 'nvidia',
      owner: podA,
      owners: [podA, podB],
      shared: true,
    }
    expect(cardOwners(card)).toEqual([podA, podB])
  })
})

describe('withClusterArg', () => {
  const steps: SuggestedPlanStep[] = [
    {
      toolName: 'patch_resource',
      description: 'Cordon node gpu-1',
      args: {
        kind: 'Node',
        name: 'gpu-1',
        patch: '{"spec":{"unschedulable":true}}',
      },
    },
    {
      toolName: 'delete_resource',
      args: { kind: 'Pod', name: 'trainer-0', namespace: 'train' },
    },
  ]

  it('injects the viewed cluster into every step', () => {
    const out = withClusterArg(steps, 'prod-gpu')
    expect(out).toHaveLength(2)
    expect(out[0].toolName).toBe('patch_resource')
    expect(out[0].args).toEqual({
      kind: 'Node',
      name: 'gpu-1',
      patch: '{"spec":{"unschedulable":true}}',
      cluster: 'prod-gpu',
    })
    expect(out[1].args).toEqual({
      kind: 'Pod',
      name: 'trainer-0',
      namespace: 'train',
      cluster: 'prod-gpu',
    })
  })

  it('keeps steps usable without a cluster and does not mutate the input', () => {
    const out = withClusterArg(steps, undefined)
    expect(out[0].args).not.toHaveProperty('cluster')
    expect(steps[0].args).not.toHaveProperty('cluster')
    expect(out[0].args).not.toBe(steps[0].args)
  })
})
