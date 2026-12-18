import { describe, expect, it } from 'vitest'

import { parseBlastRadius, parseStepImpact } from './changeplans'

describe('parseBlastRadius', () => {
  it('parses a full blast radius payload', () => {
    const raw = JSON.stringify({
      clusters: ['cluster-a'],
      namespaces: ['default', 'gpu-infer'],
      resources: ['Deployment/trainer', 'Node/gpu-1'],
      nodes: ['gpu-1'],
      affectedGpuCount: 8,
      affectedWorkloads: 2,
      riskLevel: 'critical',
      riskReasons: ['drain_node disrupts node gpu-1'],
      hasDestructiveStep: true,
    })
    const br = parseBlastRadius(raw)
    expect(br).toEqual({
      clusters: ['cluster-a'],
      namespaces: ['default', 'gpu-infer'],
      resources: ['Deployment/trainer', 'Node/gpu-1'],
      nodes: ['gpu-1'],
      affectedGpuCount: 8,
      affectedWorkloads: 2,
      riskLevel: 'critical',
      riskReasons: ['drain_node disrupts node gpu-1'],
      hasDestructiveStep: true,
    })
  })

  it('returns null for absent or malformed payloads', () => {
    expect(parseBlastRadius(undefined)).toBeNull()
    expect(parseBlastRadius('')).toBeNull()
    expect(parseBlastRadius('not json')).toBeNull()
    expect(parseBlastRadius('["array"]')).toBeNull()
    expect(parseBlastRadius('42')).toBeNull()
    expect(parseBlastRadius('null')).toBeNull()
  })
})

describe('parseStepImpact', () => {
  it('parses a step impact payload', () => {
    const raw = JSON.stringify({
      cluster: 'cluster-a',
      namespace: 'gpu-infer',
      kind: 'Deployment',
      name: 'trainer',
      node: '',
      resource: 'Deployment/trainer',
      riskLevel: 'high',
      riskReasons: ['deletes workload Deployment/trainer with 3 replica(s)'],
      replicas: 3,
      pods: 3,
      gpuRequests: 8,
      workloads: ['gpu-infer/Deployment/trainer'],
      destructive: true,
    })
    const impact = parseStepImpact(raw)
    expect(impact).not.toBeNull()
    expect(impact?.replicas).toBe(3)
    expect(impact?.pods).toBe(3)
    expect(impact?.gpuRequests).toBe(8)
    expect(impact?.riskLevel).toBe('high')
    expect(impact?.destructive).toBe(true)
  })

  it('keeps a valid but empty object and rejects malformed payloads', () => {
    expect(parseStepImpact('{}')).toEqual({})
    expect(parseStepImpact(undefined)).toBeNull()
    expect(parseStepImpact('')).toBeNull()
    expect(parseStepImpact('not json')).toBeNull()
    expect(parseStepImpact('"string"')).toBeNull()
  })
})
