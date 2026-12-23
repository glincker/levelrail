// DEV only: two demo NAS boxes, one failing single drive and one healthy pair, their shares, and what is backed up where.
import type {
  BackupCoverage,
  CoverageRow,
  CoverageState,
} from '../../types/backupCoverage'
import type { AreaRead } from './noFixture'
import { NO_FIXTURE } from './noFixture'

const SINGLE = 'nas.home.arpa'
const PAIR = 'backup-nas.home.arpa'
const TB = 1_000_000_000_000

const snmp = (host: string) => ({
  host,
  port: 161,
  username: 'levelrail-monitor',
  auth_protocol: 'sha',
  priv_protocol: 'aes',
})

const disk = (name: string, status: string, level: string, temp: number) => ({
  name,
  model: 'HAT3300-4T',
  status,
  health: 'normal',
  temperature_c: temp,
  level,
})

const volume = (name: string, freeTb: number, totalTb: number) => ({
  name,
  status: 'normal',
  free_bytes: freeTb * TB,
  total_bytes: totalTb * TB,
  used_percent: Math.round((1 - freeTb / totalTb) * 100),
  level: 'ok',
})

function health(host: string) {
  const single = host === SINGLE
  return {
    host,
    reachable: true,
    checked_at: new Date().toISOString(),
    status: single ? 'critical' : 'ok',
    problems: single
      ? ['disk Disk 1: status system_partition_failed, 41 C']
      : [],
    system: {
      model: single ? 'DS124' : 'DS224+',
      version: 'DSM 7.2',
      temperature_c: single ? 43 : 37,
      status: 'ok',
    },
    disks: single
      ? [disk('Disk 1', 'system_partition_failed', 'critical', 41)]
      : [
          disk('Disk 1', 'normal', 'ok', 34),
          disk('Disk 2', 'normal', 'ok', 35),
        ],
    volumes: [single ? volume('Volume 1', 1.1, 3.8) : volume('Volume 1', 2, 4)],
  }
}

const share = (id: string, name: string, host: string, path: string) => ({
  id,
  name,
  protocol: 'cifs',
  host,
  remote_path: path,
  username: 'levelrail',
  created_at: '2026-01-10T09:00:00Z',
})

const row = (
  kind: CoverageRow['kind'],
  name: string,
  state: CoverageState,
  target_id?: string,
  app_name?: string,
): CoverageRow => ({
  kind,
  name,
  app_name,
  state,
  target_id,
  primary_action: state === 'unprotected' ? 'protect' : 'backup_now',
  last_backup_at:
    target_id && state !== 'never_ran'
      ? new Date(Date.now() - 9 * 3_600_000).toISOString()
      : undefined,
  total_bytes: 0,
  backup_count: target_id && state !== 'never_ran' ? 7 : 0,
  encrypted: true,
})

const ROWS = [
  row('database', 'shop-db', 'verified', 'nas-target'),
  row('volume', 'library', 'unverified', 'nas-target', 'photos'),
  row('volume', 'uploads', 'unverified', 'nas-target', 'wiki'),
  row('database', 'auth-db', 'verified', 'offsite-target'),
  row('volume', 'vault', 'verified', 'offsite-target', 'passwords'),
  row('database', 'notes-db', 'unprotected'),
  row('volume', 'config', 'unprotected', undefined, 'home-assistant'),
]

const count = (state: CoverageState) =>
  ROWS.filter((r) => r.state === state).length

const coverage = (): BackupCoverage => ({
  summary: {
    total: ROWS.length,
    protected: ROWS.length - count('unprotected'),
    verified: count('verified'),
    unverified: count('unverified'),
    never_ran: 0,
    failing: 0,
    unprotected: count('unprotected'),
    scratch: 0,
    storage_bytes: 0,
  },
  resources: ROWS,
  targets: [
    { id: 'nas-target', name: 'NAS nightly', provider: 'share' },
    { id: 'offsite-target', name: 'Offsite', provider: 'r2' },
  ],
  defaults: { schedule: '0 3 * * *', retain: 7, retain_days: 30 },
  encryption: { enabled: true, key_stored_off_box: true },
})

export const nasRead: AreaRead = (data, url) => {
  const demo = data.apps.length > 0
  switch (url.pathname) {
    case '/api/v1/nas/snmp':
      return { hosts: demo ? [snmp(SINGLE), snmp(PAIR)] : [] }
    case '/api/v1/nas/snmp/health':
      return health(url.searchParams.get('host') ?? SINGLE)
    case '/api/v1/network-shares':
      return demo
        ? [
            share('nas-media', 'media', SINGLE, '/media'),
            share('nas-dumps', 'dumps', SINGLE, '/backups'),
          ]
        : NO_FIXTURE
    case '/api/v1/backup-targets':
      return demo
        ? [
            {
              id: 'nas-target',
              name: 'NAS nightly',
              provider: 'share',
              share_id: 'nas-dumps',
              bucket: 'levelrail',
              created_at: '2026-01-10T09:00:00Z',
              encrypt_dumps: true,
            },
            {
              id: 'offsite-target',
              name: 'Offsite',
              provider: 'r2',
              bucket: 'home-backups',
              created_at: '2026-01-10T09:00:00Z',
              encrypt_dumps: true,
            },
          ]
        : NO_FIXTURE
    case '/api/v1/backups/coverage':
      return demo ? coverage() : NO_FIXTURE
    default:
      return NO_FIXTURE
  }
}
