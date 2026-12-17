#!/usr/bin/env node
// Sync the embedded AI Infra Atlas catalog from the static index.html.
// Usage: node scripts/sync-ai-infra-atlas.mjs [path/to/ai-infra-atlas/index.html]
import fs from 'node:fs'
import path from 'node:path'
import vm from 'node:vm'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const repoRoot = path.resolve(here, '..')
const sourcePath = path.resolve(
  process.cwd(),
  process.argv[2] || path.join(repoRoot, '..', 'ai-infra-atlas', 'index.html')
)
const outputPath = path.join(repoRoot, 'pkg', 'atlas', 'catalog.json')

const html = fs.readFileSync(sourcePath, 'utf8')
const match = html.match(/window\.ATLAS_DATA\s*=\s*(\[[\s\S]*?\]);/)
if (!match) {
  console.error(`window.ATLAS_DATA not found in ${sourcePath}`)
  process.exit(1)
}

const sandbox = { window: {} }
vm.createContext(sandbox)
vm.runInContext(`window.ATLAS_DATA = ${match[1]};`, sandbox)
const data = sandbox.window.ATLAS_DATA
if (!Array.isArray(data) || data.length === 0) {
  console.error('ATLAS_DATA is empty or not an array')
  process.exit(1)
}

const catalog = {
  version: new Date().toISOString().slice(0, 10),
  source: 'https://fadewalk.github.io/ai-infra-atlas/',
  components: data.map((item) => ({
    id: item.id,
    name: item.name,
    layer: item.layer,
    tags: item.tags || [],
    rel: item.rel || '',
    org: item.org || '',
    description: item.desc || '',
    why: item.why || '',
    hot: Boolean(item.hot),
    link: item.link || '',
    linkText: item.linkText || '',
    doc: item.doc || '',
    docText: item.docText || '',
  })),
}

fs.writeFileSync(outputPath, `${JSON.stringify(catalog, null, 2)}\n`)
console.log(`wrote ${catalog.components.length} components to ${outputPath}`)
