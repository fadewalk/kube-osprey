import { describe, expect, it } from 'vitest'

import {
  cardOwners,
  finOpsQueryParams,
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
