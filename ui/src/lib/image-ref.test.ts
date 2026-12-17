import { describe, expect, it } from 'vitest'

import { imageRepo, imageTag } from './image-ref'

describe('imageTag', () => {
  it('reads the tag after the registry port and repository', () => {
    expect(imageTag('registry.local:5000/team/api:v1.24.3')).toBe('v1.24.3')
  })

  it('reports <none> when the reference carries no tag', () => {
    expect(imageTag('nginx')).toBe('<none>')
    expect(imageTag('registry.local:5000/team/api')).toBe('<none>')
  })

  it('ignores a digest suffix', () => {
    expect(imageTag('nginx:1.25@sha256:abc123')).toBe('1.25')
  })
})

describe('imageRepo', () => {
  it('strips the tag while keeping the registry port', () => {
    expect(imageRepo('registry.local:5000/team/api:v1.24.3')).toBe(
      'registry.local:5000/team/api'
    )
  })

  it('returns the reference unchanged when no tag is present', () => {
    expect(imageRepo('nginx')).toBe('nginx')
    expect(imageRepo('registry.local:5000/team/api')).toBe(
      'registry.local:5000/team/api'
    )
  })

  it('round-trips with imageTag for tagged images', () => {
    const image = 'ghcr.io/acme/worker:2026.12.14'
    expect(`${imageRepo(image)}:${imageTag(image)}`).toBe(image)
  })
})
