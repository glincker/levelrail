// DEV only: plugin list, beta switches, marketplace and Scaleway wizard reads for the preview scenarios.
import type { Plugin, PluginKey } from '../../queries/plugins'
import type { MarketplaceCatalog } from '../../queries/pluginMarketplace'
import type {
  NodeProviderRegionResource,
  NodeProviderSizeResource,
  NodeProvisionResource,
  NodeProvisionStatus,
} from '../../types/nodeProvision'
import type { BetaFeature } from '../../types/resourceAdvisor'

const DAY = 24 * 3600_000
const ago = (ms: number) => new Date(Date.now() - ms).toISOString()

// Every gated feature the sidebar can lock; switched on per scenario.
export const EXPERIMENTAL_IDS = [
  'ai-chat',
  'ai-models',
  'load-balancer',
  'iac',
  'access-roles',
  'global-environments',
  'resource-advisor',
  'cli-console',
  'mobile-api',
  'saml-scim',
  'plugins',
  'git-push',
  'canvas',
] as const

export function betaFeatureRows(enabledIds: readonly string[]): BetaFeature[] {
  return EXPERIMENTAL_IDS.map((id) => ({
    id,
    name: id
      .split('-')
      .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
      .join(' '),
    summary: `Preview of ${id.replace(/-/g, ' ')}.`,
    enabled: enabledIds.includes(id),
    enabled_by: enabledIds.includes(id) ? 'setting' : 'none',
    toggleable: true,
    applies_live: true,
    pending_restart: false,
    requires_restart: false,
    env_hint: '',
    docs_path: `/${id}`,
    maturity: id === 'plugins' || id === 'canvas' ? 'beta' : 'experimental',
    locked: false,
  }))
}

function plugin(
  name: string,
  kind: string,
  description: string,
  over: Partial<Plugin> = {},
): Plugin {
  return {
    name,
    version: '1.2.0',
    kind,
    publisher: 'Levelrail',
    description,
    image: `registry.example.com/plugins/${name}:1.2.0`,
    digest: `sha256:${name.length.toString(16).padStart(2, '0')}${'ab'.repeat(31)}`,
    manifest: '',
    key_id: 'key-levelrail',
    requested_abilities: ['network'],
    approved_abilities: ['network'],
    outbound_hosts: [`api.${name}.example.com`],
    config_json: '{}',
    state: 'enabled',
    running: true,
    health: 'healthy',
    verification: 'verified',
    fix: '',
    panels: [],
    approved_at: ago(2 * DAY),
    approved_by: 'dana.whitfield@example.com',
    installed_at: ago(3 * DAY),
    installed_by: 'dana.whitfield@example.com',
    last_error: '',
    egress_mode: 'proxy',
    ...over,
  }
}

export function pluginRows(withScaleway: boolean): Plugin[] {
  const rows = [
    plugin(
      'fake-cloud',
      'cloud_provider',
      'Test cloud used to try the provider flow.',
    ),
    plugin(
      'slack-relay',
      'notification_channel',
      'Posts alerts to a Slack channel.',
      {
        version: '0.9.3',
        verification: 'unsigned',
      },
    ),
    plugin(
      'cloudflare-dns',
      'dns_provider',
      'Manages DNS records through the Cloudflare API.',
      {
        version: '2.0.1',
      },
    ),
  ]
  if (withScaleway)
    rows.unshift(
      plugin('scaleway', 'cloud_provider', 'Create servers on Scaleway.', {
        version: '1.0.0',
        outbound_hosts: ['api.scaleway.com'],
      }),
    )
  return rows
}

export const PLUGIN_KEYS: PluginKey[] = [
  {
    key_id: 'key-levelrail',
    name: 'Levelrail',
    public_key: 'MCowBQYDK2VwAyEAexampleexampleexampleexampleexample0=',
    added_at: ago(30 * DAY),
    added_by: 'system',
  },
]

export const MARKETPLACE: MarketplaceCatalog = {
  entries: [],
  sources: [
    {
      id: 'official',
      name: 'Levelrail catalog',
      url: 'https://plugins.example.com/catalog.json',
      root_key_id: 'key-levelrail',
      builtin: true,
      status: 'ok',
      error: '',
      error_kind: '',
      sequence: 12,
      generated_at: ago(DAY),
      fetched_at: ago(3600_000),
      plugin_count: 0,
    },
  ],
}

export const SCALEWAY_REGIONS: NodeProviderRegionResource[] = [
  { id: 'fr-par', name: 'Paris (fr-par)' },
  { id: 'nl-ams', name: 'Amsterdam (nl-ams)' },
  { id: 'pl-waw', name: 'Warsaw (pl-waw)' },
]

function size(
  id: string,
  vcpus: number,
  memoryGb: number,
  diskGb: number,
  price: string,
): NodeProviderSizeResource {
  return {
    id,
    name: id,
    vcpus,
    memory_mb: memoryGb * 1024,
    disk_gb: diskGb,
    price_monthly: price,
    currency: 'EUR',
  }
}

export const SCALEWAY_SIZES: NodeProviderSizeResource[] = [
  size('DEV1-S', 2, 2, 20, '7.99'),
  size('DEV1-M', 3, 4, 40, '15.99'),
  size('GP1-XS', 4, 16, 150, '39.99'),
  size('GP1-S', 8, 32, 300, '79.99'),
  size('PRO2-XXS', 2, 8, 50, '24.49'),
]

const PROVISION_STEPS: NodeProvisionStatus[] = [
  'creating',
  'booting',
  'enrolling',
  'ready',
]

interface Provision {
  input: Record<string, unknown>
  polls: number
}

// Walks creating, booting, enrolling and ready, one status per read.
export function createProvisions() {
  const all = new Map<string, Provision>()
  let seq = 0
  const view = (id: string, p: Provision): NodeProvisionResource => {
    const status =
      PROVISION_STEPS[Math.min(p.polls, PROVISION_STEPS.length - 1)] ?? 'ready'
    const str = (k: string) =>
      typeof p.input[k] === 'string' ? String(p.input[k]) : ''
    return {
      id,
      provider: str('provider'),
      region: str('region'),
      size: str('size'),
      name: str('name'),
      role: str('role') || 'general',
      status,
      ip_address: status === 'creating' ? undefined : '51.158.20.14',
      node_id: status === 'ready' ? 'scw-fr-par-1' : undefined,
      created_at: ago(60_000),
      updated_at: new Date().toISOString(),
    }
  }
  return {
    start(input: Record<string, unknown>): NodeProvisionResource {
      seq += 1
      const id = `prov-${seq}`
      const p: Provision = { input, polls: 0 }
      all.set(id, p)
      return view(id, p)
    },
    read(id: string): NodeProvisionResource | null {
      const p = all.get(id)
      if (!p) return null
      const out = view(id, p)
      p.polls += 1
      return out
    },
  }
}
