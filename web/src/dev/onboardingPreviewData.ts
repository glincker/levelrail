// DEV only: what a small, healthy server would answer in the onboarding preview.
import type { RoleResource } from '../queries/roles'
import type { TokenResource } from '../types/token'
import type { DoctorCheck, DoctorReport } from '../queries/systemDoctor'
import type {
  MarketplaceCatalog,
  MarketplaceEntry,
} from '../queries/pluginMarketplace'
import { MARKETPLACE } from './fixtures/pluginFixtures'

const check = (
  check_id: string,
  group: string,
  name: string,
  message: string,
  extra: Partial<DoctorCheck> = {},
): DoctorCheck => ({
  code: check_id,
  check_id,
  group,
  name,
  message,
  status: 'ok',
  ...extra,
})

export const PREVIEW_DOCTOR: DoctorReport = {
  ok: true,
  checks: [
    check('docker', 'runtime', 'Docker daemon', 'reachable'),
    check('docker_version', 'runtime', 'Docker version', '27.0.0'),
    check('disk_space', 'host', 'Disk space', '120 GiB free of 200 GiB'),
    check('ram', 'host', 'Memory', '8.0 GiB free of 16 GiB'),
    check('cpu', 'host', 'CPU', '2 cores'),
    check('database', 'host', 'Control plane database', 'reachable'),
    check('data_dir_writable', 'host', 'Data directory', 'writable'),
    check('hardware_health', 'host', 'Hardware health', 'no disk errors', {
      status: 'unknown',
      message: 'not readable from this machine',
    }),
    check(
      'port_http',
      'network',
      'Port 80 available',
      "in use by this control plane's own ingress, as expected",
      { code: 'port_80' },
    ),
    check(
      'port_https',
      'network',
      'Port 443 available',
      "in use by this control plane's own ingress, as expected",
      { code: 'port_443' },
    ),
    check('firewall', 'network', 'Firewall', 'ports 80 and 443 are open'),
    check(
      'control_plane_backup',
      'backups',
      'Control plane backup',
      'No backup storage is set up yet.',
      { status: 'warn', class: 'recommendation' },
    ),
  ],
}

/** cliToken is the credential a finished CLI sign in leaves behind. */
export const cliToken = (at: number): TokenResource => ({
  id: 'preview-cli',
  name: 'cli-pairing',
  abilities: ['read', 'write', 'deploy'],
  created_at: new Date(at).toISOString(),
})

const role = (
  name: string,
  abilities: RoleResource['abilities'],
): RoleResource => ({ name, abilities, description: '', builtin: true })

export const PREVIEW_ROLES: RoleResource[] = [
  role('viewer', ['read']),
  role('operator', ['read', 'write', 'deploy']),
  role('admin', ['root']),
]

const plugin = (
  id: string,
  name: string,
  category: string,
  summary: string,
  extra: Partial<MarketplaceEntry> = {},
): MarketplaceEntry => ({
  id,
  name,
  summary,
  categories: [category],
  icon: id,
  publisher: 'GLINCKER',
  publisher_key_id: 'key-levelrail',
  publisher_key_name: 'Levelrail',
  version: '0.1.0',
  abilities: ['read'],
  outbound_hosts: [],
  digest: `sha256:${id}`,
  changelog: '',
  min_version: '',
  source_id: 'official',
  source_name: 'Levelrail catalog',
  verified: true,
  key_trusted: true,
  installed: false,
  installed_version: '',
  update_available: false,
  compatible: true,
  ...extra,
})

/** The plugins this repository ships, so the preview shows nothing that does not exist. */
export const PREVIEW_MARKETPLACE: MarketplaceCatalog = {
  ...MARKETPLACE,
  entries: [
    plugin(
      'mailgun',
      'Mailgun',
      'notifications',
      'Emails each alert through the Mailgun HTTP API.',
    ),
    plugin(
      'matrix',
      'Matrix',
      'notifications',
      'Posts alerts to a Matrix room with a bot access token.',
    ),
    plugin(
      'scaleway',
      'Scaleway',
      'cloud',
      'European cloud with Instances billed by the hour.',
      { installed: true, installed_version: '0.1.0' },
    ),
    plugin(
      'twilio',
      'Twilio SMS',
      'notifications',
      'Sends a short SMS for each alert through Twilio.',
    ),
    plugin(
      'zulip',
      'Zulip',
      'notifications',
      'Posts alerts to a Zulip stream topic as a bot.',
    ),
    plugin(
      'alibabacloud',
      'Alibaba Cloud DNS',
      'dns',
      'Lists zones and manages DNS records in Alibaba Cloud DNS.',
      { compatible: false, min_version: '2.1.0' },
    ),
  ],
}

// ref: 283ad6cf08bf
