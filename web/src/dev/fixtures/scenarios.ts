// DEV only: the data each scenario serves. Latency and error modes live in the interceptor.
import { PROVIDER_CATALOG_FIXTURE } from './providerCatalog'
import { EXPERIMENTAL_IDS, pluginRows } from './pluginFixtures'
import type { Plugin } from '../../queries/plugins'
import type { AppListEntry } from '../../types/appDetail'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import type { Deployment, DeploymentStatus } from '../../types/deployment'
import type { Domain } from '../../queries/domains'
import type { Builder } from '../../queries/builders'
import type { Cluster } from '../../types/clusters'
import type { CloudAccount } from '../../types/cloudAccounts'
import type { NodeProviderResource } from '../../types/nodeProvision'
import type { ProjectResource } from '../../types/projectDetail'
import type { TeamResource } from '../../queries/teams'
import type { UserResource } from '../../queries/users'
import type { AlertRule } from '../../types/alerts'
import type { MeshConnectivity, NodeMove } from '../../types/nodeMoves'
import { fleetData } from './fleetScenario'
import type { UsageSettings } from '../../types/usage'
import {
  ago,
  hours,
  makeAlert,
  makeApp,
  makeBuilder,
  makeCloudAccount,
  makeCluster,
  makeDatabase,
  makeDeploy,
  makeDomain,
  makeNode,
  makeProject,
  makeProvider,
  makeTeam,
  makeUser,
  minutes,
  pick,
  type AppState,
  type NodeFixture,
} from './factories'

export const SCENARIO_NAMES = [
  'empty',
  'single',
  'rich',
  'connected',
  'viewer',
  'fleet',
  'stress',
  'slow',
  'error',
  'loading',
] as const
export type ScenarioName = (typeof SCENARIO_NAMES)[number]

export interface ScenarioData {
  nodes: NodeFixture[]
  apps: AppListEntry[]
  databases: DatabaseListEntry[]
  domains: Domain[]
  deployments: Deployment[]
  projects: ProjectResource[]
  builders: Builder[]
  clusters: Cluster[]
  providers: NodeProviderResource[]
  providerCatalog: Record<string, unknown>[]
  cloudAccounts: CloudAccount[]
  teams: TeamResource[]
  users: UserResource[]
  alerts: AlertRule[]
  // Beta switches the dev-mode read reports as on; drives the sidebar and the Plugins page guard.
  experimental: string[]
  plugins: Plugin[]
  mesh?: MeshConnectivity
  moves?: NodeMove[]
  usagePrices?: UsageSettings
}

const PROVIDER_IDS = [
  'hetzner',
  'digitalocean',
  'aws',
  'gcp',
  'azure',
  'oracle',
  'vultr',
  'linode',
]
const OWNER = makeUser('u-1', 'Dana Whitfield', {
  role: 'owner',
  is_first_user: true,
  abilities: ['root'],
})

// The signed in demo user, so ability gated controls (install, admin sheets) are clickable.
export const DEV_USERNAME = OWNER.email

function localNode(): NodeFixture {
  return makeNode('local', {
    name: 'this-server',
    is_local: true,
    resource_count: 0,
  })
}

function emptyData(): ScenarioData {
  return {
    nodes: [localNode()],
    apps: [],
    databases: [],
    domains: [],
    deployments: [],
    projects: [],
    builders: [],
    clusters: [],
    providers: PROVIDER_IDS.map((p) => makeProvider(p, false)),
    providerCatalog: [],
    cloudAccounts: [],
    teams: [
      makeTeam('t-1', 'Personal', {
        default: true,
        role: 'owner',
        member_count: 1,
      }),
    ],
    users: [OWNER],
    alerts: [],
    experimental: [],
    plugins: [],
  }
}

function singleData(): ScenarioData {
  const base = emptyData()
  const app = makeApp('hello-web')
  return {
    ...base,
    nodes: [
      makeNode('local', {
        name: 'this-server',
        is_local: true,
        resource_count: 2,
      }),
    ],
    apps: [app],
    databases: [makeDatabase('hello-db', 'postgres', '16')],
    domains: [makeDomain('hello.example.com', 'hello-web')],
    deployments: [makeDeploy('d0001', 'hello-web', 'ready', hours(2))],
  }
}

const APP_STATES: AppState[] = [
  'running',
  'running',
  'running',
  'stopped',
  'failed',
  'deploying',
]
const APP_WORDS = [
  'web',
  'api',
  'worker',
  'cron',
  'admin',
  'docs',
  'billing',
  'search',
  'auth',
  'media',
]
const PROJECTS = ['storefront', 'platform', 'data-lab', 'internal-tools']
const ENGINES: Array<[string, string]> = [
  ['postgres', '16'],
  ['mysql', '8.4'],
  ['mariadb', '11'],
  ['mongodb', '7'],
  ['redis', '7.4'],
  ['clickhouse', '24'],
  ['valkey', '8'],
  ['postgres', '15'],
]
const DEPLOY_STATUSES: DeploymentStatus[] = [
  'ready',
  'ready',
  'ready',
  'failed',
  'building',
  'queued',
  'canceled',
  'rolled_back',
  'superseded',
  'held',
]

function richData(): ScenarioData {
  const nodes = [
    makeNode('edge-fra-1', {
      region: 'hetzner-fsn1',
      provider: 'hetzner',
      resource_count: 9,
    }),
    makeNode(
      'edge-nyc-2',
      { region: 'do-nyc3', provider: 'digitalocean', resource_count: 8 },
      'warn',
    ),
    makeNode(
      'db-ash-1',
      { region: 'aws-us-east-1', provider: 'aws', resource_count: 6 },
      'critical',
    ),
    makeNode('lab-home', { region: 'home-lab', resource_count: 3 }, 'offline'),
    makeNode(
      'build-sgp-1',
      { region: 'vultr-sgp', provider: 'vultr', resource_count: 4 },
      'draining',
    ),
    makeNode('local', {
      name: 'this-server',
      is_local: true,
      resource_count: 0,
    }),
  ]
  const apps = Array.from({ length: 30 }, (_, i) => {
    const name = `${pick(PROJECTS, i)}-${pick(APP_WORDS, i)}${i >= 10 ? `-${i}` : ''}`
    return makeApp(
      name,
      {
        node_id: pick(nodes.slice(0, 5), i).node.id,
        project_id: `p-${(i % 4) + 1}`,
      },
      pick(APP_STATES, i),
    )
  })
  const storefront = apps[0]
  if (storefront) {
    storefront.status = { label: 'Running', variant: 'success' }
    storefront.summary = { ready: 'true', last_deploy_at: ago(minutes(8)) }
  }
  const databases = ENGINES.map(([engine, version], i) =>
    makeDatabase(`${engine}-${i + 1}`, engine, version, {
      node_id: pick(nodes.slice(0, 5), i).node.id,
      project_id: `p-${(i % 4) + 1}`,
    }),
  )
  const certDays = [90, 60, 21, 6, 2, -3, 45, 30, 75, 12, 88, 14]
  const domains = certDays.map((left, i) =>
    makeDomain(`${pick(apps, i).name}.example.com`, pick(apps, i).name, {
      tls_days_left: left,
      fallback: i === 5,
      waf_enabled: i % 3 === 0,
      has_redirect: i % 4 === 0,
      maintenance_enabled: i === 7,
      has_basic_auth: i === 9,
    }),
  )
  const deployments = Array.from({ length: 60 }, (_, i) =>
    makeDeploy(
      `d${String(i + 1).padStart(4, '0')}`,
      pick(apps, i).name,
      pick(DEPLOY_STATUSES, i),
      minutes(8 + i * 41),
    ),
  )
  if (storefront) {
    deployments.unshift(
      makeDeploy('storefront-0003', storefront.name, 'ready', hours(8)),
      makeDeploy('storefront-0002', storefront.name, 'ready', hours(30)),
      makeDeploy('storefront-0001', storefront.name, 'failed', hours(72)),
    )
  }
  const accounts = ['hetzner', 'digitalocean', 'aws'].map((p, i) =>
    makeCloudAccount(`ca-${i + 1}`, p),
  )
  return {
    nodes,
    apps,
    databases,
    domains,
    deployments,
    projects: PROJECTS.map((n, i) => makeProject(`p-${i + 1}`, n)),
    builders: [
      makeBuilder('builder-fra', {
        status: 'busy',
        slots_used: 3,
        active_builds: 3,
      }),
      makeBuilder('builder-sgp', {
        status: 'pressure',
        pressure: 'warn',
        waiting: 2,
      }),
      makeBuilder('builder-mac', {
        os: 'darwin',
        arch: 'arm64',
        tier: 'personal',
        status: 'offline',
        last_seen_at: ago(hours(9)),
      }),
    ],
    clusters: [
      makeCluster('prod-eks', { kind: 'remote' }),
      makeCluster('edge-k3s', { kind: 'agent' }),
      makeCluster('staging-gke', { last_check_class: 'unreachable' }),
    ],
    providers: PROVIDER_IDS.map((p, i) => makeProvider(p, i < 3)),
    providerCatalog: PROVIDER_CATALOG_FIXTURE,
    cloudAccounts: accounts,
    teams: [
      makeTeam('t-1', 'Acme Engineering', {
        default: true,
        role: 'owner',
        member_count: 12,
      }),
      makeTeam('t-2', 'Growth', { member_count: 5 }),
      makeTeam('t-3', 'Contractors', { role: 'viewer', member_count: 3 }),
    ],
    users: [
      OWNER,
      makeUser('u-2', 'Ravi Patel', { role: 'operator' }),
      makeUser('u-3', 'Mei Lin', { role: 'viewer', abilities: ['read'] }),
      makeUser('u-4', 'Tomas Novak', { disabled: true }),
    ],
    alerts: apps.slice(0, 6).map((a, i) =>
      makeAlert(`al-${i + 1}`, a.name, {
        firing: i < 2,
        last_value: i < 2 ? 94 : 40,
      }),
    ),
    experimental: [...EXPERIMENTAL_IDS],
    plugins: pluginRows(false),
  }
}

// Scaleway installed, enabled and connected, with one server already provisioned.
function connectedData(): ScenarioData {
  const base = richData()
  return {
    ...base,
    nodes: [
      makeNode('scw-par-1', {
        region: 'scaleway-fr-par',
        provider: 'scaleway',
        resource_count: 3,
      }),
      ...base.nodes,
    ],
    providers: [
      ...base.providers,
      makeProvider('scaleway', true, { label: 'Scaleway prod' }),
    ],
    providerCatalog: base.providerCatalog.map((row) =>
      row.id === 'scaleway'
        ? { ...row, source: 'plugin', installed: true }
        : row,
    ),
    plugins: pluginRows(true),
  }
}

// Same data as rich, signed in as a read only user.
function viewerData(): ScenarioData {
  const base = richData()
  const viewer = { ...OWNER, role: 'viewer', abilities: ['read' as const] }
  return {
    ...base,
    users: [viewer, ...base.users.filter((u) => u.id !== OWNER.id)],
  }
}

const LONG =
  'quarterly-reporting-pipeline-and-customer-facing-analytics-dashboard-service'
const WEIRD = [
  'مرحبا-خدمة-الدفع',
  'こんにちは世界のサービス',
  'приложение-с-очень-длинным-названием',
  'emoji-app-🚀🔥',
  'a'.repeat(63),
]

function stressData(): ScenarioData {
  const base = richData()
  const apps = Array.from({ length: 200 }, (_, i) => {
    const name =
      i % 9 === 0
        ? `${LONG}-${i}`
        : i % 7 === 0
          ? `${pick(WEIRD, i)}-${i}`
          : `svc-${i}`
    const app = makeApp(
      name,
      {
        node_id: pick(base.nodes.slice(0, 5), i).node.id,
        domains: [
          `${'deep.'.repeat(i % 6)}${name
            .slice(0, 40)
            .toLowerCase()
            .replace(/[^a-z0-9.-]/g, 'x')}.customer-example-domain.co.uk`,
        ],
        port: i % 5 === 0 ? 0 : 65535,
        replicas: i % 11 === 0 ? 0 : i % 13 === 0 ? 9999 : 2,
        description:
          i % 4 === 0 ? undefined : 'x'.repeat(i % 3 === 0 ? 400 : 40),
      },
      pick(APP_STATES, i),
    )
    if (i % 17 === 0) delete app.summary
    return app
  })
  const nodes = base.nodes.map((n, i) => {
    if (i === 0) {
      const usage = {
        ...n.usage,
        cpu_percent: 187,
        memory_usage_bytes: 9_999_999_999_999,
        disk_used_bytes: n.usage.disk_total_bytes
          ? n.usage.disk_total_bytes * 1.4
          : 0,
      }
      return { ...n, usage }
    }
    if (i === 1)
      return {
        ...n,
        node: { ...n.node, name: LONG, region: undefined, address: undefined },
        usage: { ...n.usage, cpu_percent: 0, memory_usage_bytes: 0 },
      }
    return n
  })
  return {
    ...base,
    nodes,
    apps,
    domains: base.domains.map((d, i) => ({
      ...d,
      domain: `${'very-long-subdomain-label.'.repeat(2 + (i % 2))}${LONG.slice(0, 30)}.example.com`,
    })),
    deployments: Array.from({ length: 120 }, (_, i) =>
      makeDeploy(
        `s${String(i + 1).padStart(4, '0')}`,
        pick(apps, i).name,
        pick(DEPLOY_STATUSES, i),
        minutes(5 + i * 17),
        {
          commit_message: 'fix: '.concat(
            'very long commit message that keeps going and going '.repeat(4),
          ),
          author: i % 2 === 0 ? 'ünïcödé-áuthor' : 'ربيع',
        },
      ),
    ),
    teams: [
      ...base.teams,
      makeTeam('t-4', 'Team '.concat('N'.repeat(70)), { member_count: 0 }),
    ],
  }
}

export function buildScenario(name: ScenarioName): ScenarioData {
  switch (name) {
    case 'empty':
      return emptyData()
    case 'single':
      return singleData()
    case 'stress':
      return stressData()
    case 'error':
    case 'loading':
    case 'slow':
    case 'rich':
      return richData()
    case 'connected':
      return connectedData()
    case 'viewer':
      return viewerData()
    case 'fleet':
      return fleetData(richData())
  }
}
