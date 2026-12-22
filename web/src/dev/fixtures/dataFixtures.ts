// DEV only: database, topology and backup form reads derived from the scenario data.
import type { DatabaseVersions } from '../../types/databaseVersions'
import type { FieldDescriptorSet } from '../../types/fieldDescriptor'
import type {
  ProjectTopologyEdge,
  ProjectTopologyGraph,
  ProjectTopologyNode,
} from '../../types/projectTopology'
import type { ReconcileCondition } from '../../types/deploy'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'
import { ago, days, hours } from './factories'

const BACKUP_FIELDS: FieldDescriptorSet = {
  name: 'backup-targets',
  fields: [
    {
      id: 'kind',
      key: 'kind',
      type: 'select',
      label_key: 'backupTargets.kind',
      help_key: 'backupTargets.kindHelp',
      options: ['s3', 'local'],
      default: 's3',
      required: true,
      secret: false,
      doc: 'Where backups are written.',
    },
    {
      id: 'bucket',
      key: 'bucket',
      type: 'string',
      label_key: 'backupTargets.bucket',
      help_key: 'backupTargets.bucketHelp',
      required: true,
      secret: false,
      show_when: [{ field: 'kind', equals: ['s3'] }],
      placeholder: 'my-backups',
      doc: 'Bucket name.',
    },
    {
      id: 'secret_key',
      key: 'secret_key',
      type: 'secret',
      label_key: 'backupTargets.secretKey',
      help_key: 'backupTargets.secretKeyHelp',
      required: true,
      secret: true,
      show_when: [{ field: 'kind', equals: ['s3'] }],
      doc: 'Access secret.',
    },
  ],
}

function dbStatus(): ReconcileCondition[] {
  return [
    {
      Type: 'Ready',
      Status: 'True',
      Reason: 'Running',
      Message: 'Database is accepting connections.',
      LastTransitionTime: ago(hours(6)),
    },
  ]
}

function dbVersions(engine: string): DatabaseVersions {
  return {
    engine,
    origin: 'embedded',
    freshness: 'ok',
    generated_at: ago(days(2)),
    source: {},
    versions: [
      { version: '17', channel: 'stable', recommended: true },
      { version: '16', channel: 'stable', recommended: false },
      { version: '15', channel: 'lts', recommended: false },
      { version: '13', channel: 'eol', recommended: false, eol: ago(days(30)) },
    ],
  }
}

function topology(data: ScenarioData, projectId: string): ProjectTopologyGraph {
  const apps = data.apps.filter((a) => a.project_id === projectId)
  const dbs = data.databases.filter((d) => d.project_id === projectId)
  const nodes: ProjectTopologyNode[] = [
    ...apps.map((a) => ({
      id: `app:${a.name}`,
      kind: 'app' as const,
      label: a.name,
      status: a.status,
    })),
    ...dbs.map((d) => ({
      id: `database:${d.name}`,
      kind: 'database' as const,
      label: d.name,
      status: d.status,
    })),
  ]
  const edges: ProjectTopologyEdge[] = []
  const first = dbs[0]
  if (first)
    for (const a of apps)
      edges.push({
        from: `app:${a.name}`,
        to: `database:${first.name}`,
        kind: 'database_binding',
      })
  return { nodes, edges }
}

function movePreview(url: URL, isApp: boolean, name = '') {
  return {
    kind: isApp ? 'app' : 'database',
    resource: decodeURIComponent(name),
    from_node_id: '',
    to_node_id: url.searchParams.get('node_id') ?? '',
    stateful: !isApp,
    volumes: [],
    method: isApp ? undefined : 'volume_copy',
    image_transfer: 'image_pull',
    downtime: !isApp,
    allowed: true,
  }
}

export function dataRead(data: ScenarioData, url: URL): unknown {
  const path = url.pathname.replace(/^\/api\/v1/, '')
  if (path === '/backup-targets/field-descriptors') return BACKUP_FIELDS
  if (path === '/database-versions')
    return dbVersions(url.searchParams.get('engine') ?? 'postgres')
  const dbStat = /^\/databases\/([^/]+)\/status$/.exec(path)
  if (dbStat) return dbStatus()
  const topo = /^\/projects\/([^/]+)\/topology$/.exec(path)
  if (topo) return topology(data, decodeURIComponent(topo[1] ?? ''))
  if (/^\/projects\/[^/]+\/canvas-draft$/.test(path))
    return { ops: [], placements: {}, hash: '' }
  if (path === '/mesh/connectivity')
    return data.mesh ?? { nodes: [], pairs: [], checked_at: ago(0) }
  if (path === '/node-moves') return data.moves ?? []
  const check = /^\/(apps|databases)\/([^/]+)\/move\/preview$/.exec(path)
  if (check && data.mesh) return movePreview(url, check[1] === 'apps', check[2])
  if (path === '/usage/settings' && data.usagePrices) return data.usagePrices
  const move = /^\/node-moves\/([^/]+)$/.exec(path)
  if (move) return data.moves?.find((m) => m.id === move[1]) ?? NO_FIXTURE
  return NO_FIXTURE
}
