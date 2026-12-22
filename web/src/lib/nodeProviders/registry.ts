import type { NodeProviderMethod } from '../../types/nodeProvision'
import type { ProviderCatalogEntry } from './catalog'

// The one place that knows which providers the wizard, picker, orbit and
// permission panels offer. A new provider is one entry here plus its locale
// keys and its CLOUD_PROVIDERS presentation entry.
export interface NodeProviderEntry {
  id: string
  /** BrandIcon key from the shared thesvg pipeline. */
  brand: string
  /** Display name where no translation is loaded (summaries, orbit labels). */
  label: string
  nameKey: string
  hintKey: string
  /** Short intro shown when the API sent no summary; the one place built ins carry it. */
  summaryKey: string
  /** Least privilege copy, absent when the provider ships none. */
  permissionKey?: string
  /** Methods shown when the API sent no list. */
  methods: readonly NodeProviderMethod[]
  /** Rank on the orbit ring, absent when the provider is not drawn there. */
  orbit?: number
}

// Order is the order the Add node wizard lists them in.
export const NODE_PROVIDER_REGISTRY = [
  {
    id: 'hetzner',
    brand: 'hetzner',
    label: 'Hetzner',
    nameKey: 'nodeProviders.names.hetzner',
    hintKey: 'nodeProviders.hints.hetzner',
    summaryKey: 'extensions:intro.summary.hetzner',
    permissionKey: 'nodeProviders.permissions.hetzner',
    methods: ['api_token'],
    orbit: 0,
  },
  {
    id: 'vultr',
    brand: 'vultr',
    label: 'Vultr',
    nameKey: 'nodeProviders.names.vultr',
    hintKey: 'nodeProviders.hints.vultr',
    summaryKey: 'extensions:intro.summary.vultr',
    permissionKey: 'nodeProviders.permissions.vultr',
    methods: ['api_token'],
    orbit: 5,
  },
  {
    id: 'linode',
    // The thesvg linode mark is dark green and vanishes on dark themes; Akamai is the same brand.
    brand: 'akamai',
    label: 'Linode',
    nameKey: 'nodeProviders.names.linode',
    hintKey: 'nodeProviders.hints.linode',
    summaryKey: 'extensions:intro.summary.linode',
    permissionKey: 'nodeProviders.permissions.linode',
    methods: ['api_token'],
    orbit: 6,
  },
  {
    id: 'digitalocean',
    brand: 'digitalocean',
    label: 'DigitalOcean',
    nameKey: 'nodeProviders.names.digitalocean',
    hintKey: 'nodeProviders.hints.digitalocean',
    summaryKey: 'extensions:intro.summary.digitalocean',
    permissionKey: 'nodeProviders.permissions.digitalocean',
    methods: ['api_token'],
    orbit: 1,
  },
  {
    id: 'aws',
    brand: 'aws',
    label: 'AWS',
    nameKey: 'nodeProviders.names.aws',
    hintKey: 'nodeProviders.hints.aws',
    summaryKey: 'extensions:intro.summary.aws',
    permissionKey: 'nodeProviders.permissions.aws',
    methods: ['access_key', 'assume_role', 'ambient'],
    orbit: 2,
  },
  {
    id: 'azure',
    brand: 'azure',
    label: 'Azure',
    nameKey: 'nodeProviders.names.azure',
    hintKey: 'nodeProviders.hints.azure',
    summaryKey: 'extensions:intro.summary.azure',
    permissionKey: 'nodeProviders.permissions.azure',
    methods: ['service_account_json', 'workload_identity_federation'],
    orbit: 4,
  },
  {
    id: 'gcp',
    brand: 'google-cloud',
    label: 'Google Cloud',
    nameKey: 'nodeProviders.names.gcp',
    hintKey: 'nodeProviders.hints.gcp',
    summaryKey: 'extensions:intro.summary.gcp',
    permissionKey: 'nodeProviders.permissions.gcp',
    methods: ['service_account_json'],
    orbit: 3,
  },
  {
    id: 'oracle',
    // The square badge: the wordmark is 8:1 and shrinks to a few pixels inside a round logo disc.
    brand: 'oracle-badge',
    label: 'Oracle Cloud',
    nameKey: 'nodes:oracle.name',
    hintKey: 'nodes:oracle.hint',
    summaryKey: 'extensions:intro.summary.oracle',
    methods: ['api_key'],
    orbit: 7,
  },
] as const satisfies readonly NodeProviderEntry[]

export type NodeProviderId = (typeof NODE_PROVIDER_REGISTRY)[number]['id']

// Providers without a cloud API or wizard flow, still named and hinted.
const CUSTOM_ENTRY: NodeProviderEntry = {
  id: 'custom',
  brand: '',
  label: 'Custom',
  nameKey: 'nodeProviders.names.custom',
  hintKey: 'nodeProviders.hints.custom',
  summaryKey: 'extensions:intro.summary.custom',
  permissionKey: 'nodeProviders.permissions.custom',
  methods: ['manual'],
}

const BY_ID: ReadonlyMap<string, NodeProviderEntry> = new Map(
  [...NODE_PROVIDER_REGISTRY, CUSTOM_ENTRY].map((e) => [e.id, e]),
)

export function nodeProviderEntry(id: string): NodeProviderEntry | undefined {
  return BY_ID.get(id)
}

export function isNodeProviderId(id: string): id is NodeProviderId {
  return NODE_PROVIDER_REGISTRY.some((e) => e.id === id)
}

export const NODE_PROVIDER_IDS: readonly NodeProviderId[] =
  NODE_PROVIDER_REGISTRY.map((e) => e.id)

export const ORBIT_PROVIDERS: readonly NodeProviderEntry[] = [
  ...NODE_PROVIDER_REGISTRY,
]
  .filter((e) => e.orbit !== undefined)
  .sort((a, b) => (a.orbit ?? 0) - (b.orbit ?? 0))

export type NodeProviderSource = 'builtin' | 'plugin'
export type PluginProviderState = 'available' | 'installed' | 'enabled'

// Manifest kind a provider plugin will declare; the server has no such kind yet, so none match today.
export const CLOUD_PROVIDER_PLUGIN_KIND = 'cloud_provider'

export interface PluginProviderEntry {
  id: string
  source: 'plugin'
  label: string
  /** BrandIcon key, empty when unknown so the tile shows a generic mark. */
  brand: string
  state: PluginProviderState
  /** Catalog detail when the server sent it; its absence keeps the settings link. */
  catalog?: ProviderCatalogEntry
}

export type ProviderListItem =
  | { source: 'builtin'; entry: NodeProviderEntry }
  | { source: 'plugin'; entry: PluginProviderEntry }

interface PluginRecordLike {
  name: string
  kind: string
  state: 'installed' | 'enabled' | 'disabled' | 'removing'
}

interface CatalogEntryLike {
  id: string
  name: string
  categories: string[]
  installed: boolean
}

// Installed provider plugins first (they know their state), then installable catalog entries.
export function pluginProviderEntries(
  plugins: readonly PluginRecordLike[] | undefined,
  catalog: readonly CatalogEntryLike[] | undefined,
  brandOf: (id: string) => string = () => '',
): PluginProviderEntry[] {
  const out = new Map<string, PluginProviderEntry>()
  for (const p of plugins ?? []) {
    if (p.kind !== CLOUD_PROVIDER_PLUGIN_KIND || p.state === 'removing')
      continue
    out.set(p.name, {
      id: p.name,
      source: 'plugin',
      label: p.name,
      brand: brandOf(p.name),
      state: p.state === 'enabled' ? 'enabled' : 'installed',
    })
  }
  for (const c of catalog ?? []) {
    if (c.installed || out.has(c.id)) continue
    if (!c.categories.includes(CLOUD_PROVIDER_PLUGIN_KIND)) continue
    out.set(c.id, {
      id: c.id,
      source: 'plugin',
      label: c.name,
      brand: brandOf(c.id),
      state: 'available',
    })
  }
  return [...out.values()]
}

// Built in providers keep their registry order; plugin providers follow and can never shadow one.
export function mergeProviderList(
  plugins: readonly PluginProviderEntry[],
): ProviderListItem[] {
  const builtin: ProviderListItem[] = NODE_PROVIDER_REGISTRY.map((entry) => ({
    source: 'builtin',
    entry,
  }))
  const extra: ProviderListItem[] = plugins
    .filter((p) => !BY_ID.has(p.id))
    .map((entry) => ({ source: 'plugin', entry }))
  return [...builtin, ...extra]
}

// Layers the server catalog over the plugin and marketplace entries: installable rows get the in place sheet,
// installed rows behave like built ins, and a built in id can never be shadowed.
export function withProviderCatalog(
  entries: readonly PluginProviderEntry[],
  catalog: readonly ProviderCatalogEntry[],
  brandOf: (slug: string) => string,
): PluginProviderEntry[] {
  const out = new Map(entries.map((e) => [e.id, e]))
  for (const c of catalog) {
    if (c.source === 'builtin' || BY_ID.has(c.id)) continue
    const prev = out.get(c.id)
    const installed = c.installed || c.source === 'plugin'
    out.set(c.id, {
      id: c.id,
      source: 'plugin',
      label: c.name,
      brand: brandOf(c.logo) || prev?.brand || '',
      state: installed
        ? prev?.state === 'installed'
          ? 'installed'
          : 'enabled'
        : 'available',
      catalog: c,
    })
  }
  return [...out.values()]
}
