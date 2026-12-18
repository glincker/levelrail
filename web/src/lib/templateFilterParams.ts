import type { ServiceTemplateListItem } from '../queries/serviceTemplates'
import {
  ALL_CATEGORIES,
  type TemplateFacets,
  type TemplateSort,
} from './templateCatalogView'

export type MemoryBucket = 'small' | 'medium' | 'large'

const MIB = 1024 * 1024

// Edges follow common VPS plan sizes (512 MB and 2 GB), tunable per build.
export const MEMORY_SMALL_MAX_BYTES =
  Number(import.meta.env.VITE_TEMPLATE_MEMORY_SMALL_MB ?? 512) * MIB
export const MEMORY_MEDIUM_MAX_BYTES =
  Number(import.meta.env.VITE_TEMPLATE_MEMORY_MEDIUM_MB ?? 2048) * MIB

export const MEMORY_BUCKETS: readonly MemoryBucket[] = [
  'small',
  'medium',
  'large',
]

/** memoryBucketOf returns undefined when the catalog has no memory advisory. */
export function memoryBucketOf(
  template: Pick<ServiceTemplateListItem, 'recommended_memory_bytes'>,
): MemoryBucket | undefined {
  const bytes = template.recommended_memory_bytes
  if (bytes === undefined || !Number.isFinite(bytes)) return undefined
  if (bytes <= MEMORY_SMALL_MAX_BYTES) return 'small'
  if (bytes <= MEMORY_MEDIUM_MAX_BYTES) return 'medium'
  return 'large'
}

export function countMemoryBuckets(
  templates: readonly ServiceTemplateListItem[],
): Record<MemoryBucket, number> {
  const counts: Record<MemoryBucket, number> = {
    small: 0,
    medium: 0,
    large: 0,
  }
  for (const tpl of templates) {
    const bucket = memoryBucketOf(tpl)
    if (bucket) counts[bucket] += 1
  }
  return counts
}

/** filterByMemory keeps templates in the bucket; unknown memory never matches a set bucket. */
export function filterByMemory(
  templates: readonly ServiceTemplateListItem[],
  bucket: MemoryBucket | undefined,
): ServiceTemplateListItem[] {
  if (!bucket) return [...templates]
  return templates.filter((tpl) => memoryBucketOf(tpl) === bucket)
}

export interface TemplateFilterState {
  search: string
  category: string
  sort: TemplateSort
  verifiedOnly: boolean
  facets: TemplateFacets
  memory?: MemoryBucket
}

export const EMPTY_FILTER_STATE: TemplateFilterState = {
  search: '',
  category: ALL_CATEGORIES,
  sort: 'relevance',
  verifiedOnly: false,
  facets: {},
}

/** Raw URL search shape; every key optional so shared links stay short. */
export interface TemplateFilterSearch {
  q?: string
  cat?: string
  sort?: TemplateSort
  verified?: true
  license?: NonNullable<TemplateFacets['licenseClass']>
  arch?: NonNullable<TemplateFacets['arch']>
  access?: 'ip'
  tag?: string
  mem?: MemoryBucket
}

const SORTS: readonly TemplateSort[] = ['relevance', 'name', 'memory']
const LICENSES: readonly NonNullable<TemplateFacets['licenseClass']>[] = [
  'permissive',
  'copyleft',
  'network-copyleft',
  'source-available',
  'proprietary',
]
const ARCHES: readonly NonNullable<TemplateFacets['arch']>[] = [
  'amd64',
  'arm64',
]

function text(value: unknown): string | undefined {
  return typeof value === 'string' && value.trim() !== ''
    ? value.trim()
    : undefined
}

function oneOf<T extends string>(
  value: unknown,
  allowed: readonly T[],
): T | undefined {
  return allowed.find((item) => item === value)
}

/** parseFilterSearch drops unknown or malformed values instead of throwing. */
export function parseFilterSearch(
  search: Record<string, unknown>,
): TemplateFilterSearch {
  const out: TemplateFilterSearch = {
    q: text(search.q),
    cat: text(search.cat),
    sort: oneOf(search.sort, SORTS),
    verified:
      search.verified === true || search.verified === 'true' ? true : undefined,
    license: oneOf(search.license, LICENSES),
    arch: oneOf(search.arch, ARCHES),
    access: search.access === 'ip' ? 'ip' : undefined,
    tag: text(search.tag),
    mem: oneOf(search.mem, MEMORY_BUCKETS),
  }
  return out
}

export function stateFromSearch(
  search: TemplateFilterSearch,
): TemplateFilterState {
  return {
    search: search.q ?? '',
    category: search.cat ?? ALL_CATEGORIES,
    sort: search.sort ?? 'relevance',
    verifiedOnly: search.verified === true,
    facets: {
      licenseClass: search.license,
      arch: search.arch,
      access: search.access,
      tag: search.tag,
    },
    memory: search.mem,
  }
}

/** stateToSearch omits defaults so the URL is empty when nothing is filtered. */
export function stateToSearch(
  state: TemplateFilterState,
): TemplateFilterSearch {
  return {
    q: state.search.trim() || undefined,
    cat: state.category === ALL_CATEGORIES ? undefined : state.category,
    sort: state.sort === 'relevance' ? undefined : state.sort,
    verified: state.verifiedOnly ? true : undefined,
    license: state.facets.licenseClass,
    arch: state.facets.arch,
    access: state.facets.access,
    tag: state.facets.tag,
    mem: state.memory,
  }
}

export function activeFilterCount(state: TemplateFilterState): number {
  return Object.values(stateToSearch(state)).filter((v) => v !== undefined)
    .length
}

// ref: 4c2d95db0fa1
