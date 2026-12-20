import type { NodeProviderMethod } from '../../types/nodeProvision'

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
    permissionKey: 'nodeProviders.permissions.gcp',
    methods: ['service_account_json'],
    orbit: 3,
  },
  {
    id: 'oracle',
    brand: 'oracle',
    label: 'Oracle Cloud',
    nameKey: 'nodes:oracle.name',
    hintKey: 'nodes:oracle.hint',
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
