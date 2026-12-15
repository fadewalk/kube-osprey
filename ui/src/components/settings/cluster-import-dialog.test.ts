import { describe, expect, it } from 'vitest'

import { parseKubeconfig } from './cluster-import-dialog'

const validKubeconfig = `
apiVersion: v1
kind: Config
clusters:
  - name: prod
    cluster:
      server: https://k8s.example.com:6443
contexts:
  - name: prod-admin
    context:
      cluster: prod
      user: admin
  - name: prod-viewer
    context:
      cluster: prod
      user: viewer
`

describe('parseKubeconfig', () => {
  it('returns null for empty input', () => {
    expect(parseKubeconfig('  ')).toBeNull()
  })

  it('extracts context names and the api server', () => {
    const parsed = parseKubeconfig(validKubeconfig)
    expect(parsed?.error).toBe('')
    expect(parsed?.contexts).toEqual(['prod-admin', 'prod-viewer'])
    expect(parsed?.server).toBe('https://k8s.example.com:6443')
  })

  it('rejects kubeconfigs without contexts', () => {
    const parsed = parseKubeconfig('apiVersion: v1\nkind: Config\nclusters: []')
    expect(parsed?.error).toBe('No contexts found in kubeconfig')
  })

  it('reports YAML syntax errors instead of throwing', () => {
    const parsed = parseKubeconfig('clusters: [unclosed')
    expect(parsed?.error).not.toBe('')
    expect(parsed?.contexts).toEqual([])
  })
})
