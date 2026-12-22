import type { BrandIconName } from '../components/BrandIcon'
import type { AppListEntry } from '../types/appDetail'
import type { BackupReadiness } from '../types/backupReadiness'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { statusBucket } from './appsListView'
import { engineBrand } from './engineBrand'

export type StationState =
  | 'failing'
  | 'noBackup'
  | 'checkBackup'
  | 'deploying'
  | 'running'
  | 'asleep'
  | 'stopped'

export interface Station {
  key: string
  kind: 'app' | 'database'
  name: string
  brand: BrandIconName | null
  /** Image an app runs, used to find a logo when it has no icon. */
  image?: string
  state: StationState
}

// Trouble boards first, so a narrow screen shows it without scrolling.
const ORDER: Record<StationState, number> = {
  failing: 0,
  deploying: 1,
  noBackup: 2,
  checkBackup: 2,
  running: 3,
  asleep: 4,
  stopped: 4,
}

/** Up to this many resources the track shows every one. */
export const TRACK_ALL = Number(import.meta.env.VITE_DASHBOARD_TRACK_ALL ?? 6)
/** Past that it shows only trouble and deploys, this many at most. */
export const TRACK_MAX = Number(import.meta.env.VITE_DASHBOARD_TRACK_MAX ?? 5)

const TROUBLE: ReadonlySet<StationState> = new Set([
  'failing',
  'noBackup',
  'checkBackup',
  'deploying',
])

function databaseState(
  db: DatabaseListEntry,
  readiness: BackupReadiness | undefined,
): StationState {
  const bucket = statusBucket(db)
  if (bucket !== 'running') return bucket
  const check = readiness?.resources.find(
    (r) => r.kind === 'database' && r.name === db.name,
  )
  if (check?.verdict !== 'not_ready' && check?.verdict !== 'at_risk')
    return bucket
  return check.reasons.some((r) => r.code === 'no_backup')
    ? 'noBackup'
    : 'checkBackup'
}

export function buildStations(
  apps: readonly AppListEntry[],
  databases: readonly DatabaseListEntry[],
  readiness?: BackupReadiness,
): Station[] {
  const seen = new Map<string, Station>()
  for (const a of apps) {
    seen.set(`app:${a.name}`, {
      key: `app:${a.name}`,
      kind: 'app',
      name: a.name,
      brand: a.icon ? engineBrand(a.icon) : null,
      image: a.image,
      state: statusBucket(a),
    })
  }
  for (const d of databases) {
    seen.set(`database:${d.name}`, {
      key: `database:${d.name}`,
      kind: 'database',
      name: d.name,
      brand: engineBrand(d.engine),
      state: databaseState(d, readiness),
    })
  }
  return [...seen.values()].sort((a, b) => ORDER[a.state] - ORDER[b.state])
}

/** Counts come from the fleet totals, since the page only loads a sample of apps. */
export function foldStations(
  stations: readonly Station[],
  totals: { apps: number; runningApps: number; failingApps: number },
) {
  const trouble = stations.filter((s) => TROUBLE.has(s.state))
  const databases = stations.filter((s) => s.kind === 'database')
  const fits = totals.apps + databases.length <= TRACK_ALL
  // Nothing wrong and nothing moving means no track at all.
  const shown =
    trouble.length === 0
      ? []
      : fits
        ? [...stations]
        : trouble.slice(0, TRACK_MAX)
  const count = (
    of: readonly Station[],
    kind: Station['kind'],
    state: StationState,
  ) => of.filter((s) => s.kind === kind && s.state === state).length
  const apps = Math.max(0, totals.runningApps - count(shown, 'app', 'running'))
  const dbs =
    count(databases, 'database', 'running') -
    count(shown, 'database', 'running')
  const appsFailing = Math.max(
    0,
    totals.failingApps - count(shown, 'app', 'failing'),
  )
  const dbsFailing =
    count(databases, 'database', 'failing') -
    count(shown, 'database', 'failing')
  return {
    shown,
    moreFailing: appsFailing + dbsFailing,
    moreHealthy: apps + dbs,
    failingTo: appsFailing > 0 ? ('/apps' as const) : ('/databases' as const),
    healthyTo: apps > 0 ? ('/apps' as const) : ('/databases' as const),
  }
}

// ref: 39c9d460f51c
