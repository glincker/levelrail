import type { DocsManifest } from '../types/docs'

// Doc-relative source path <-> in-app /help route path convention.
// Mirrored in scripts/build-docs-manifest.mjs (Node, runs outside the
// TS build), which must stay in sync with this file.
export function filePathToRoutePath(relFile: string): string {
  if (relFile === 'README.md') return '/'
  return `/${relFile.replace(/\.md$/, '')}`
}

export function routePathToFilePath(routePath: string): string {
  if (routePath === '/' || routePath === '') return 'README.md'
  return `${routePath.replace(/^\//, '')}.md`
}

/** Splits "path#anchor" into ["path", "#anchor"] (empty string when there's no anchor). */
export function splitHash(path: string): [base: string, hash: string] {
  const hashIndex = path.indexOf('#')
  if (hashIndex === -1) return [path, '']
  return [path.slice(0, hashIndex), path.slice(hashIndex)]
}

export interface Neighbour {
  route: string
  title: string
}

// Previous and next published page; manifest key order is docs.json order.
export function docsNeighbours(
  manifest: DocsManifest,
  routePath: string,
): { prev: Neighbour | null; next: Neighbour | null } {
  const ordered = Object.entries(manifest.pages).filter(
    ([, page]) => typeof page.section === 'string',
  )
  const at = ordered.findIndex(([route]) => route === routePath)
  if (at < 0) return { prev: null, next: null }
  const pick = (i: number): Neighbour | null => {
    const hit = ordered[i]
    return hit ? { route: hit[0], title: hit[1].title } : null
  }
  return { prev: pick(at - 1), next: pick(at + 1) }
}
