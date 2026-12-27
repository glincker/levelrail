// DEV only: reads behind the updates pages and the storage and DNS dialogs.
import type {
  DnsRecordsResponse,
  DnsZoneOverview,
  DnsZonesResponse,
} from '../../types/dns'
import type { StorageDefaults, StorageProvider } from '../../types/storage'
import type { UpdateCenter } from '../../queries/updateCenter'
import type { UpdateSettings } from '../../queries/updates'
import type { UpgradeScheduleStatus } from '../../queries/upgradeSchedule'

const PROVIDERS: StorageProvider[] = [
  {
    id: 'aws',
    label: 'Amazon S3',
    default_region: 'us-east-1',
    path_style: false,
    needs_account_id: false,
    needs_region: true,
    needs_endpoint: false,
  },
]

const UPDATE_SETTINGS: UpdateSettings = {
  channel: 'stable',
  auto_update_enabled: false,
}

const UPGRADE_SCHEDULE: UpgradeScheduleStatus = {
  available: true,
  server_timezone: 'UTC',
  now: '2026-01-01T00:00:00Z',
  active: null,
  recent: [],
  next_window: null,
}

const UPDATE_CENTER: UpdateCenter = {
  pending_total: 1,
  unknown_total: 0,
  classes: [
    {
      class: 'images',
      status: 'pending',
      pending: 1,
      unknown: 0,
      checked: 4,
      risk: 'low',
      link: '/apps',
      items: [
        {
          id: 'storefront-web',
          name: 'storefront-web',
          current: '1.4.2',
          target: '1.4.3',
          risk: 'low',
          undo: { kind: 'redeploy_previous', note: 'Redeploy 1.4.2' },
          link: '/apps/storefront-web',
          backup: { state: 'no_data' },
          can_apply: true,
        },
      ],
    },
  ],
}

const CAPS = {
  proxied: false,
  routing: false,
  health_checks: false,
  apex_cname: false,
}

const ZONE = {
  id: 'zone-1',
  name: 'example.com',
  provider: 'cloudflare',
  name_servers: ['ns1.example.net'],
}

const ZONES: DnsZonesResponse = {
  provider: 'cloudflare',
  providers: ['cloudflare'],
  capabilities: CAPS,
  zones: [ZONE],
}

const OVERVIEW: DnsZoneOverview = {
  zone: ZONE,
  capabilities: CAPS,
  counts: { A: 1 },
  total: 1,
}

const RECORDS: DnsRecordsResponse = {
  zone: ZONE,
  provider: 'cloudflare',
  capabilities: CAPS,
  records: [
    { name: 'app.example.com', type: 'A', ttl: 300, values: ['203.0.113.10'] },
  ],
  total: 1,
}

const DEFAULTS: StorageDefaults = { classes: ['backups'], defaults: [] }

const BODIES: Record<string, unknown> = {
  '/api/v1/storage/providers': PROVIDERS,
  '/api/v1/storage/destinations': [],
  '/api/v1/storage/defaults': DEFAULTS,
  '/api/v1/updates/settings': UPDATE_SETTINGS,
  '/api/v1/updates/schedule': UPGRADE_SCHEDULE,
  '/api/v1/update-center': UPDATE_CENTER,
  '/api/v1/dns/zones': ZONES,
  '/api/v1/dns/zones/example.com': OVERVIEW,
  '/api/v1/dns/zones/example.com/records': RECORDS,
  '/api/v1/dns/templates': [],
  '/api/v1/dns/health-checks': [],
}

export function dialogRead(path: string): unknown {
  return BODIES[path]
}

// ref: a2e5dbb1c3c7
