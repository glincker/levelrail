const LOCALE_RE = /[\\/]src[\\/]locales[\\/]([^\\/]+)[\\/]([^\\/]+)\.json$/

// Loaded before first render: grouping would drag their whole area into first load.
const BOOT_NAMESPACES = new Set(['common', 'sidebarCustomize', 'dashboard'])

// Catalogues big enough to push their area chunk over its budget on their own.
const OWN_CHUNK_NAMESPACES = new Set(['envEditor', 'previews'])

// One chunk per language and area (the namespace's first camelCase word), so a
// screen's catalogues arrive together. Returns null to leave a module alone.
export function localeChunkName(id: string): string | null {
  const match = LOCALE_RE.exec(id)
  if (!match) return null
  const [, language, namespace] = match
  if (BOOT_NAMESPACES.has(namespace)) return null
  if (OWN_CHUNK_NAMESPACES.has(namespace)) {
    return `locale-${language}-${namespace}`
  }
  const word = /^[a-z0-9]+/.exec(namespace)?.[0]
  if (!word) return null
  return `locale-${language}-${word.replace(/s$/, '')}`
}

// A locale chunk has no dependencies, and listing it in every loader's preload
// map grew each loader by about 20 kB across 500 namespaces.
export function withoutLocaleChunks(deps: string[]): string[] {
  return deps.filter((dep) => !/(^|\/)locale-[^/]+$/.test(dep))
}
