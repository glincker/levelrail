// DEV only: three servers across two clouds with private links, one move in flight and one server offline.
import type { MeshConnectivity, NodeMove } from '../../types/nodeMoves'
import type { ScenarioData } from './scenarios'
import type { UsageSettings } from '../../types/usage'
import {
  ago,
  makeApp,
  makeDatabase,
  hours,
  makeDeploy,
  makeDomain,
  makeNode,
  makeProject,
  makeProvider,
  minutes,
} from './factories'

export const FLEET_SERVERS = ['hz-control', 'hz-worker', 'do-web'] as const

const LINK_UP = { state: 'healthy' as const, last_handshake: ago(20_000) }
const LINK_DOWN = { state: 'stale' as const, last_handshake: ago(minutes(42)) }

function connectivity(): MeshConnectivity {
  const [control, worker, offline] = FLEET_SERVERS
  const pair = (a: string, b: string, up: boolean) => ({
    a,
    b,
    status: up ? ('ok' as const) : ('down' as const),
    a_to_b: up ? LINK_UP : LINK_DOWN,
    b_to_a: up ? LINK_UP : LINK_DOWN,
  })
  return {
    nodes: FLEET_SERVERS.map((id, i) => ({
      id,
      name: id,
      mesh_address: `10.90.0.${i + 1}`,
      // Only a reachable server that is not the control plane has a round trip.
      control_rtt_ms: id === FLEET_SERVERS[1] ? 14.2 : undefined,
    })),
    pairs: [
      pair(control, worker, true),
      pair(control, offline, false),
      pair(worker, offline, false),
    ],
    checked_at: ago(15_000),
  }
}

function runningMove(): NodeMove {
  return {
    id: 'mv-1',
    kind: 'database',
    resource: 'orders-db',
    from_node_id: 'hz-control',
    to_node_id: 'hz-worker',
    stateful: true,
    volumes: ['orders-db-data'],
    phase: 'copy_volumes',
    status: 'running',
    method: 'volume_copy',
    steps: [
      { phase: 'preflight', outcome: 'ok', at: ago(minutes(3)) },
      { phase: 'prepull', outcome: 'ok', at: ago(minutes(2)) },
      { phase: 'stop_source', outcome: 'ok', at: ago(minutes(1)) },
    ],
    started_at: ago(minutes(3)),
    updated_at: ago(5_000),
  }
}

// The offline server has no price, so the missing-price path shows too.
function usagePrices(): UsageSettings {
  const node = (node_id: string, monthly_price: number) => ({
    node_id,
    name: node_id,
    monthly_price,
    vcpus: 4,
    memory_gib: 8,
    detected_vcpus: 4,
    detected_memory_gib: 8,
    priced: monthly_price > 0,
  })
  const [control, worker, offline] = FLEET_SERVERS
  return {
    settings: {
      mode: 'node',
      currency: 'EUR',
      cpu_core_hour: 0,
      mem_gib_hour: 0,
      storage_gib_month: 0,
      egress_gib: 0,
      idle_spread_pct: 0,
      basis: 'avg',
      cpu_weight_pct: 50,
    },
    nodes: [node(control, 24), node(worker, 24), node(offline, 0)],
    presets: [],
    note: '',
  }
}

export function fleetData(base: ScenarioData): ScenarioData {
  const [control, worker, offline] = FLEET_SERVERS
  const hetzner = { provider: 'hetzner', region: 'hetzner-fsn1' }
  const nodes = [
    makeNode(control, { ...hetzner, is_local: true, resource_count: 2 }),
    makeNode(worker, { ...hetzner, resource_count: 1 }),
    makeNode(
      offline,
      { provider: 'digitalocean', region: 'do-nyc3', resource_count: 1 },
      'offline',
    ),
  ]
  const project = { project_id: 'p-1' }
  const apps = [
    makeApp('shop-web', { ...project, node_id: control }),
    makeApp('shop-api', { ...project, node_id: worker }),
    makeApp('shop-cdn', { ...project, node_id: offline }, 'failed'),
  ]
  return {
    ...base,
    nodes,
    apps,
    databases: [
      makeDatabase('orders-db', 'postgres', '16', {
        ...project,
        node_id: control,
      }),
    ],
    domains: [makeDomain('shop.example.com', 'shop-web')],
    deployments: [
      makeDeploy('d0003', 'shop-cdn', 'failed', hours(3)),
      makeDeploy('d0002', 'shop-web', 'ready', hours(26)),
      makeDeploy('d0001', 'shop-api', 'ready', hours(70)),
    ],
    usagePrices: usagePrices(),
    projects: [makeProject('p-1', 'storefront')],
    providers: base.providers.map((p) =>
      p.provider === 'aws' ? makeProvider('aws', false) : p,
    ),
    cloudAccounts: base.cloudAccounts.filter((a) => a.provider !== 'aws'),
    alerts: [],
    mesh: connectivity(),
    moves: [runningMove()],
  }
}

// ref: 53fee1c36e9d
