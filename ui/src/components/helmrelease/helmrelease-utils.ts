import * as yaml from 'js-yaml'

import type {
  HelmReleaseDryRunResponse,
  HelmReleaseResource,
  RelatedResources,
} from '@/types/api'
import { getCRDResourcePath } from '@/lib/k8s'
import {
  getResourceDetailPath,
  resourceMetadataList,
  type ResourceMetadata,
} from '@/lib/resource-metadata'
import type {
  YamlDiffTreeItem,
  YamlFileTreeItem,
} from '@/components/yaml-file-tree-viewer-native'

const helmResourceMetadataByAlias = new Map<string, ResourceMetadata>(
  resourceMetadataList.flatMap((item) =>
    [item.type, item.singular, item.singularLabel, item.pluralLabel]
      .concat(item.shortLabel ? [item.shortLabel] : [])
      .map((alias) => [alias.toLowerCase(), item] as const)
  )
)
const helmResourceKindAliases = new Map([['customresourcedefinition', 'crds']])

function getHelmReleaseResourceMetadata(resource: HelmReleaseResource) {
  const kind = resource.kind.toLowerCase()
  return helmResourceMetadataByAlias.get(
    helmResourceKindAliases.get(kind) || kind
  )
}

export function getHelmReleaseResourcePath(resource: HelmReleaseResource) {
  const metadata = getHelmReleaseResourceMetadata(resource)

  if (metadata) {
    return getResourceDetailPath(
      metadata.type,
      resource.name,
      resource.namespace
    )
  }

  if (!resource.apiVersion) {
    return undefined
  }
  return getCRDResourcePath(
    `${resource.kind.toLowerCase()}s`,
    resource.apiVersion,
    resource.namespace,
    resource.name
  )
}

export function toHelmRelatedResource(
  resource: HelmReleaseResource
): RelatedResources {
  const metadata = getHelmReleaseResourceMetadata(resource)
  return {
    type: (metadata?.type ||
      `${resource.kind.toLowerCase()}s`) as RelatedResources['type'],
    apiVersion: resource.apiVersion,
    name: resource.name,
    namespace: resource.namespace,
  }
}

function getHelmRelatedResourceGroupOrder(resource: RelatedResources) {
  switch (resource.type) {
    case 'deployments':
    case 'statefulsets':
    case 'daemonsets':
    case 'replicasets':
    case 'jobs':
    case 'cronjobs':
    case 'pods':
      return 0
    case 'configmaps':
    case 'secrets':
      return 1
    case 'persistentvolumeclaims':
    case 'persistentvolumes':
      return 1.5
    case 'services':
    case 'ingresses':
      return 2
    default:
      return 3
  }
}

export function sortHelmRelatedResources(resources: RelatedResources[]) {
  return resources.slice().sort((a, b) => {
    const orderDiff =
      getHelmRelatedResourceGroupOrder(a) - getHelmRelatedResourceGroupOrder(b)
    if (orderDiff !== 0) {
      return orderDiff
    }
    const typeDiff = a.type.localeCompare(b.type)
    if (typeDiff !== 0) {
      return typeDiff
    }
    return `${a.namespace || ''}/${a.name}`.localeCompare(
      `${b.namespace || ''}/${b.name}`
    )
  })
}

export function toDryRunDiffFiles(
  resources: HelmReleaseDryRunResponse['resources'],
  options?: { ignoreMetadataChanges?: boolean }
): YamlDiffTreeItem[] {
  return resources.map((resource) => {
    let originalContent = resource.originalContent || ''
    let modifiedContent = resource.modifiedContent || ''
    let status = resource.status || 'unchanged'

    if (options?.ignoreMetadataChanges && status === 'changed') {
      originalContent = stripYamlMetadataChanges(originalContent)
      modifiedContent = stripYamlMetadataChanges(modifiedContent)
      if (originalContent === modifiedContent) {
        status = 'unchanged'
      }
    }

    return {
      path: resource.path,
      originalContent,
      modifiedContent,
      status,
    }
  })
}

function stripYamlMetadataChanges(content: string) {
  if (!content.trim()) {
    return content
  }

  try {
    const parsed = yaml.load(content)
    return yaml
      .dump(stripMetadataLabelsAndAnnotations(parsed), {
        indent: 2,
        lineWidth: -1,
        noRefs: true,
      })
      .trim()
  } catch {
    return content
  }
}

function stripMetadataLabelsAndAnnotations(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map(stripMetadataLabelsAndAnnotations)
  }
  if (!isRecord(value)) {
    return value
  }

  const next: Record<string, unknown> = {}
  for (const [key, child] of Object.entries(value)) {
    if (key === 'metadata' && isRecord(child)) {
      const metadata = stripMetadataLabelsAndAnnotations(child)
      if (!isRecord(metadata)) {
        continue
      }
      delete metadata.labels
      delete metadata.annotations
      if (Object.keys(metadata).length > 0) {
        next[key] = metadata
      }
      continue
    }
    next[key] = stripMetadataLabelsAndAnnotations(child)
  }
  return next
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export function toManifestFiles(
  manifest: string,
  defaultNamespace: string,
  resources: HelmReleaseResource[] = []
): YamlFileTreeItem[] {
  let resourceIndex = 0

  return splitManifestDocuments(manifest).flatMap((doc, index) => {
    if (isCommentOnlyManifestDocument(doc)) {
      return []
    }

    const content = trimHelmSourceComment(doc)
    let path = `manifest-${index + 1}.yaml`

    try {
      const parsed = yaml.load(doc) as
        | {
            kind?: string
            metadata?: {
              name?: string
              namespace?: string
            }
          }
        | undefined

      if (parsed?.kind && parsed.metadata?.name) {
        const resource = resources[resourceIndex]
        resourceIndex += 1
        path = manifestResourcePath(
          resource || {
            apiVersion: '',
            kind: parsed.kind,
            name: parsed.metadata.name,
            namespace: parsed.metadata.namespace || defaultNamespace,
          },
          index
        )
      }
    } catch {
      path = `manifest-${index + 1}.yaml`
    }

    return [{ path, content }]
  })
}

function splitManifestDocuments(manifest: string) {
  const docs: string[] = []
  let lines: string[] = []

  for (const line of manifest.split('\n')) {
    const marker = line.replace(/[ \t\r]+$/, '')
    if (marker === '---' || marker.startsWith('--- #')) {
      const doc = lines.join('\n').trim()
      if (doc) {
        docs.push(doc)
      }
      lines = []
      continue
    }
    lines.push(line)
  }

  const doc = lines.join('\n').trim()
  if (doc) {
    docs.push(doc)
  }
  return docs
}

function trimHelmSourceComment(content: string) {
  const lines = content.split('\n')
  if (lines[0]?.trim().startsWith('# Source:')) {
    return lines.slice(1).join('\n').trim()
  }
  return content
}

function isCommentOnlyManifestDocument(content: string) {
  return content
    .split('\n')
    .every((line) => !line.trim() || line.trim().startsWith('#'))
}

function manifestResourcePath(resource: HelmReleaseResource, index: number) {
  const scope = resource.namespace || 'cluster'
  const kind = resource.kind || 'Resource'
  const name = resource.name || `manifest-${index + 1}`
  return `${scope}/${kind}/${name}.yaml`
}

export function helmStatusToPodStatus(status: string) {
  switch (status) {
    case 'deployed':
      return 'Running'
    case 'failed':
      return 'Failed'
    case 'pending-install':
    case 'pending-upgrade':
    case 'pending-rollback':
      return 'Pending'
    case 'uninstalling':
      return 'Terminating'
    case 'uninstalled':
      return 'Completed'
    default:
      return status
  }
}
