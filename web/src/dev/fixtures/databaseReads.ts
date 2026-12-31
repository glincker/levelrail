// DEV only: the per-database reads behind the database pages, all in their quiet state.
import type { DatabaseNetwork } from '../../types/databaseAccess'
import type { DatabasePoolerResource } from '../../types/databasePooler'
import type { PITRStatus } from '../../types/pitr'
import type { Placement } from '../../types/nodeMoves'
import type { DatabaseSleep } from '../../queries/databaseSleep'
import type { DatabaseParams } from '../../queries/databaseParams'
import type {
  DatabaseDrillSchedule,
  DatabaseDrillTrend,
} from '../../queries/databaseDrillSchedule'
import type { DatabaseGrowth } from '../../queries/databaseGrowth'
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE } from './noFixture'

const ENGINE_PORTS: Record<string, number> = {
  postgres: 5432,
  mysql: 3306,
  mariadb: 3306,
  mongodb: 27017,
  clickhouse: 8123,
}
const CACHE_PORT = 6379
const WEEK_HOURS = 168

function network(data: ScenarioData, name: string): DatabaseNetwork {
  const engine = data.databases.find((d) => d.name === name)?.engine ?? ''
  const port = ENGINE_PORTS[engine] ?? CACHE_PORT
  return {
    database: name,
    running: true,
    password_required: true,
    internal: { host: name, port },
    networks: [],
    clients: [],
    verdict: { level: 'private', text: 'Private', clients: 0 },
    rules: { active: false, allow: [], can_restrict: false },
    scope: { current: 'platform' },
    tls: {
      supported: false,
      enabled: false,
      required: false,
      drift: false,
    },
    caveats: [],
  }
}

export function databaseRead(
  data: ScenarioData,
  name: string,
  tail: string,
): unknown {
  const engine = data.databases.find((d) => d.name === name)?.engine ?? ''
  switch (tail) {
    case 'backups':
    case 'restores':
    case 'clone-restores':
    case 'major-upgrades':
      return []
    case 'labels':
      return { labels: {} }
    case 'links':
      return { links: [] }
    case 'network':
      return network(data, name)
    case 'growth':
      return {
        database: name,
        engine,
        days: 30,
        interval_minutes: 60,
        retention_days: 90,
        series: [],
      } satisfies DatabaseGrowth
    case 'schema-history':
      return { changes: [], checked_at: '' }
    case 'params':
      return {
        database: name,
        engine,
        supported: false,
        params: [],
        has_pending: false,
        restart_required: false,
        previous: {},
        max_connections_ceiling: 0,
      } satisfies DatabaseParams
    case 'pitr':
      return {
        engine,
        enabled: false,
        has_base_backup: false,
      } satisfies PITRStatus
    case 'pooler':
      return {
        enabled: false,
        supported: engine === 'postgres',
        image_configured: true,
      } satisfies DatabasePoolerResource
    case 'sleep':
      return {
        name,
        sleeping: false,
        stopped: false,
        eligible: false,
        blockers: [],
      } satisfies DatabaseSleep
    case 'placement':
      return {
        kind: 'database',
        name,
        node_id: data.databases.find((d) => d.name === name)?.node_id ?? '',
        node_selector: {},
        eligible_node_ids: [],
        rejected: [],
      } satisfies Placement
    case 'drill-schedule':
      return {
        database: name,
        every: '',
        every_hours: 0,
        inherited: true,
        effective_hours: WEEK_HOURS,
      } satisfies DatabaseDrillSchedule
    case 'drills':
      return {
        database: name,
        keep: 10,
        drills: [],
      } satisfies DatabaseDrillTrend
    case 'backup-days':
      return { days: [] }
    case 'restore-estimate':
      return { database: name, known: false, samples: 0 }
    case 'drill-assertion':
      return { query: '', op: 'true', expected: '' }
    default:
      return NO_FIXTURE
  }
}

// ref: a6143e270089
