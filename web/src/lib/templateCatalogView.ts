import type {
  LicenseClass,
  ServiceTemplateListItem,
  TemplateArch,
} from '../queries/serviceTemplates'

export const ALL_CATEGORIES = 'All'
export const STARTER_KITS_CATEGORY = 'Starter Kits'

export type TemplateSort = 'relevance' | 'name' | 'memory'

/** normalizeText lowercases and strips diacritics so "cafe" finds "Café". */
export function normalizeText(value: string): string {
  return value
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()
    .trim()
}

function relevance(template: ServiceTemplateListItem, query: string): number {
  const name = normalizeText(template.name)
  if (name.startsWith(query)) return 0
  if (name.includes(query) || template.id.includes(query)) return 1
  if (normalizeText(template.category).includes(query)) return 2
  if (template.tags?.some((tag) => tag.includes(query))) return 3
  if (normalizeText(template.slogan).includes(query)) return 4
  return -1
}

export interface TemplateFacets {
  licenseClass?: LicenseClass
  arch?: TemplateArch
  /** ip keeps only templates that work on a bare IP. */
  access?: 'ip'
  /** Keeps only templates carrying this tag slug. */
  tag?: string
}

/** facetsMatch applies the license-class and architecture filters; unknown never matches a set filter. */
function facetsMatch(
  template: ServiceTemplateListItem,
  facets: TemplateFacets,
): boolean {
  if (facets.licenseClass && template.license?.class !== facets.licenseClass) {
    return false
  }
  if (facets.arch) {
    const state = template.arch?.[facets.arch]
    if (state !== 'tested' && state !== 'published') return false
  }
  if (facets.tag && !template.tags?.includes(facets.tag)) return false
  if (facets.access === 'ip' && template.needs_domain === true) return false
  return true
}

export function filterTemplates(
  templates: readonly ServiceTemplateListItem[],
  query: string,
  category: string,
  verifiedOnly = false,
  facets: TemplateFacets = {},
): ServiceTemplateListItem[] {
  const q = normalizeText(query)
  return templates.filter(
    (template) =>
      (!verifiedOnly || template.verified === true) &&
      facetsMatch(template, facets) &&
      (category === ALL_CATEGORIES || template.category === category) &&
      (q === '' || relevance(template, q) >= 0),
  )
}

export function sortTemplates(
  templates: readonly ServiceTemplateListItem[],
  sort: TemplateSort,
  query = '',
): ServiceTemplateListItem[] {
  const out = [...templates]
  const byName = (a: ServiceTemplateListItem, b: ServiceTemplateListItem) =>
    a.name.localeCompare(b.name)
  if (sort === 'name') return out.sort(byName)
  if (sort === 'memory') {
    const mem = (t: ServiceTemplateListItem) =>
      t.recommended_memory_bytes ?? Number.POSITIVE_INFINITY
    return out.sort((a, b) => {
      const diff = mem(a) - mem(b)
      return diff === 0 || Number.isNaN(diff) ? byName(a, b) : diff
    })
  }
  const q = normalizeText(query)
  if (q === '') return out
  const rank = (t: ServiceTemplateListItem) => {
    const r = relevance(t, q)
    return r < 0 ? 5 : r
  }
  return out.sort((a, b) => rank(a) - rank(b))
}

export function countCategories(
  templates: readonly ServiceTemplateListItem[],
): [string, number][] {
  const counts = new Map<string, number>()
  for (const t of templates)
    counts.set(t.category, (counts.get(t.category) ?? 0) + 1)
  return Array.from(counts.entries()).sort(
    (a, b) => b[1] - a[1] || a[0].localeCompare(b[0]),
  )
}

/** collectTags lists every tag in the catalog, most used first, then alphabetical. */
export function collectTags(
  templates: readonly ServiceTemplateListItem[],
): string[] {
  const counts = new Map<string, number>()
  for (const tpl of templates)
    for (const tag of tpl.tags ?? [])
      counts.set(tag, (counts.get(tag) ?? 0) + 1)
  return Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([tag]) => tag)
}

/** memoryTier maps a recommended-memory advisory to 1..3 meter bars. */
export function memoryTier(bytes: number): 1 | 2 | 3 {
  const mib = bytes / (1024 * 1024)
  if (mib <= 256) return 1
  if (mib <= 1024) return 2
  return 3
}

/** Lifts recently used templates (newest first), then favorites, above the rest. */
export function pinTemplates<T extends { id: string }>(
  templates: T[],
  pins: { favorites: string[]; recent: string[] } | undefined,
): T[] {
  if (!pins) return templates
  const rank = (id: string) => {
    const recent = pins.recent.indexOf(id)
    if (recent >= 0) return recent
    return pins.recent.length + (pins.favorites.includes(id) ? 0 : 1)
  }
  return [...templates].sort((a, b) => rank(a.id) - rank(b.id))
}
