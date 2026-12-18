/**
 * Helpers for reasoning about OCI image references without pulling in a parser.
 * An image reference may carry a registry port (`registry.local:5000/team/api:v1`),
 * so the tag separator is the last colon that appears after the last slash.
 */

function splitReference(image: string): string {
  return image.split('@')[0]
}

function tagIndex(reference: string): number {
  const lastSlash = reference.lastIndexOf('/')
  const lastColon = reference.lastIndexOf(':')
  return lastColon > lastSlash ? lastColon : -1
}

export function imageTag(image: string): string {
  const reference = splitReference(image)
  const index = tagIndex(reference)
  return index >= 0 ? reference.slice(index + 1) : '<none>'
}

export function imageRepo(image: string): string {
  const reference = splitReference(image)
  const index = tagIndex(reference)
  return index >= 0 ? reference.slice(0, index) : reference
}
