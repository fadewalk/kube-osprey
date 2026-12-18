import { load } from 'js-yaml'

export interface ParsedKubeconfig {
  error: string
  contexts: string[]
  server: string
}

export function parseKubeconfig(config: string): ParsedKubeconfig | null {
  if (!config.trim()) return null
  try {
    const doc = load(config) as {
      contexts?: { name?: string }[]
      clusters?: { cluster?: { server?: string } }[]
    } | null
    if (!doc || typeof doc !== 'object') {
      return {
        error: 'Not a valid kubeconfig document',
        contexts: [],
        server: '',
      }
    }
    const contexts = (doc.contexts ?? [])
      .map((context) => context?.name)
      .filter((name): name is string => Boolean(name))
    const server = doc.clusters?.[0]?.cluster?.server ?? ''
    if (contexts.length === 0) {
      return { error: 'No contexts found in kubeconfig', contexts, server }
    }
    return { error: '', contexts, server }
  } catch (parseError) {
    return {
      error: parseError instanceof Error ? parseError.message : 'Invalid YAML',
      contexts: [],
      server: '',
    }
  }
}
