import type {
  DocPageMeta,
  DocsManifest,
  DocsSearchBodies,
  ShippedDocsManifest,
} from '../types/docs'
import { stripHeadingId, uniqueSlug } from './slugify'

// Rebuilds heading ids the same way the rendered page anchors them, per page.
export function hydrateDocsManifest(m: ShippedDocsManifest): DocsManifest {
  const pages: Record<string, DocPageMeta> = {}
  for (const [route, page] of Object.entries(m.pages)) {
    const seen = new Map<string, number>()
    pages[route] = {
      ...page,
      headings: page.headings.map(([text, level]) => ({
        id: uniqueSlug(text, seen),
        text: stripHeadingId(text),
        level,
      })),
    }
  }
  return { categories: m.categories, pages }
}

// One typed wrapper around the dynamic import of the manifest virtual
// module, used by every /help route's loader instead of importing it
// statically (see routes/help.tsx's own comment for why: this route
// shell is reachable from the always-loaded app chrome, and a static
// import would pull all 32 pages' headings into the main bundle).
export function loadDocsManifest(): Promise<DocsManifest> {
  return (
    import('virtual:docs-manifest') as Promise<{
      default: ShippedDocsManifest
    }>
  ).then((mod) => hydrateDocsManifest(mod.default))
}

// Search text is split out so the eager manifest chunk stays small; fetched
// on the first search from the bundled asset, no network beyond our own origin.
export function loadDocsSearchBodies(): Promise<DocsSearchBodies> {
  return (
    import('virtual:docs-search-bodies') as Promise<{
      default: DocsSearchBodies
    }>
  ).then((mod) => mod.default)
}
