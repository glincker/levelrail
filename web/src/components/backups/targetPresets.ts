import type {
  BackupProvider,
  CreateBackupTargetRequest,
} from '../../types/backupTarget'

export type PresetId =
  | 'r2'
  | 'b2'
  | 'wasabi'
  | 'aws'
  | 'gcs'
  | 'spaces'
  | 'hetzner'
  | 'scaleway'
  | 'ovh'
  | 'vultr'
  | 'minio'
  | 'local'

const PRESET_BRAND: Record<PresetId, string> = {
  r2: 'cloudflare',
  b2: 'backblaze',
  wasabi: 'wasabi',
  aws: 's3',
  gcs: 'google-cloud-storage',
  spaces: 'digitalocean',
  hetzner: 'hetzner',
  scaleway: 'scaleway',
  ovh: 'ovhcloud',
  vultr: 'vultr',
  minio: 'minio',
  local: '',
}

/** presetBrand is the brand mark key for a preset; empty means no vendor mark. */
export function presetBrand(id: PresetId): string {
  return PRESET_BRAND[id]
}

/** presetStorage is the server's storage name for reusing keys; null when there is nothing to reuse. */
export function presetStorage(id: PresetId): string | null {
  if (id === 'local') return null
  return id === 'b2' ? 'backblaze' : id
}

// Mirrors HostHints in internal/connhub/storage_table.go, which decides what the server accepts.
const PRESET_HOSTS: [string, PresetId][] = [
  ['amazonaws.com', 'aws'],
  ['scw.cloud', 'scaleway'],
  ['r2.cloudflarestorage.com', 'r2'],
  ['digitaloceanspaces.com', 'spaces'],
  ['storage.googleapis.com', 'gcs'],
  ['vultrobjects.com', 'vultr'],
  ['your-objectstorage.com', 'hetzner'],
  ['io.cloud.ovh.net', 'ovh'],
  ['backblazeb2.com', 'b2'],
  ['wasabisys.com', 'wasabi'],
  ['minio', 'minio'],
]

/** presetForEndpoint names the vendor behind a typed S3 endpoint, or null when unknown. */
export function presetForEndpoint(endpoint: string): PresetId | null {
  let host: string
  try {
    host = new URL(endpoint.trim()).hostname.toLowerCase()
  } catch {
    return null
  }
  return PRESET_HOSTS.find(([hint]) => host.includes(hint))?.[1] ?? null
}

export interface TargetPreset {
  id: PresetId
  provider: BackupProvider
  /** Endpoint pattern; {region} is replaced. Empty means AWS' own. */
  endpoint: string
  region: string
  /** Whether the operator must supply the endpoint by hand. */
  endpointRequired: boolean
  /** Backups on the same machine do not survive the machine. */
  sameMachine: boolean
}

export const TARGET_PRESETS: TargetPreset[] = [
  {
    id: 'r2',
    provider: 'r2',
    endpoint: 'https://<account-id>.r2.cloudflarestorage.com',
    region: 'auto',
    endpointRequired: true,
    sameMachine: false,
  },
  {
    id: 'b2',
    provider: 'custom',
    endpoint: 'https://s3.{region}.backblazeb2.com',
    region: 'us-west-004',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'wasabi',
    provider: 'custom',
    endpoint: 'https://s3.{region}.wasabisys.com',
    region: 'us-east-1',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'aws',
    provider: 'aws',
    endpoint: '',
    region: 'us-east-1',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'gcs',
    provider: 'custom',
    endpoint: 'https://storage.googleapis.com',
    region: 'auto',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'spaces',
    provider: 'custom',
    endpoint: 'https://{region}.digitaloceanspaces.com',
    region: 'nyc3',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'hetzner',
    provider: 'custom',
    endpoint: 'https://{region}.your-objectstorage.com',
    region: 'fsn1',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'scaleway',
    provider: 'custom',
    endpoint: 'https://s3.{region}.scw.cloud',
    region: 'fr-par',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'ovh',
    provider: 'custom',
    endpoint: 'https://s3.{region}.io.cloud.ovh.net',
    region: 'gra',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'vultr',
    provider: 'custom',
    endpoint: 'https://{region}.vultrobjects.com',
    region: 'ewr1',
    endpointRequired: false,
    sameMachine: false,
  },
  {
    id: 'minio',
    provider: 'custom',
    endpoint: 'https://minio.example.com',
    region: 'us-east-1',
    endpointRequired: true,
    sameMachine: false,
  },
  {
    id: 'local',
    provider: 'custom',
    endpoint: 'http://127.0.0.1:9000',
    region: 'us-east-1',
    endpointRequired: false,
    sameMachine: true,
  },
]

export interface TargetFormValues {
  name: string
  bucket: string
  region: string
  endpoint: string
  accessKeyId: string
  secretAccessKey: string
}

export function presetById(id: PresetId): TargetPreset {
  const found = TARGET_PRESETS.find((p) => p.id === id)
  if (!found) throw new Error(`unknown backup target preset ${id}`)
  return found
}

/** resolveEndpoint fills the preset's endpoint pattern, or returns what the operator typed. */
export function resolveEndpoint(
  preset: TargetPreset,
  typed: string,
  region: string,
): string {
  const explicit = typed.trim()
  if (explicit) return explicit
  if (preset.endpointRequired && preset.id !== 'local') return ''
  return preset.endpoint.replace('{region}', region.trim() || preset.region)
}

/** buildTargetRequest turns form values into the API body, or returns the first missing field. */
export function buildTargetRequest(
  preset: TargetPreset,
  v: TargetFormValues,
  useConnection = '',
):
  { request: CreateBackupTargetRequest } | { missing: keyof TargetFormValues } {
  const endpoint = resolveEndpoint(preset, v.endpoint, v.region)
  if (!v.name.trim()) return { missing: 'name' }
  if (!v.bucket.trim()) return { missing: 'bucket' }
  if (preset.provider !== 'aws' && !endpoint) return { missing: 'endpoint' }
  if (!useConnection && !v.accessKeyId.trim()) return { missing: 'accessKeyId' }
  if (!useConnection && !v.secretAccessKey)
    return { missing: 'secretAccessKey' }
  const region = v.region.trim() || preset.region
  return {
    request: {
      name: v.name.trim(),
      provider: preset.provider,
      bucket: v.bucket.trim(),
      ...(region ? { region } : {}),
      ...(preset.provider !== 'aws' ? { endpoint } : {}),
      access_key_id: useConnection ? '' : v.accessKeyId.trim(),
      secret_access_key: useConnection ? '' : v.secretAccessKey,
      ...(useConnection ? { use_connection: useConnection } : {}),
    },
  }
}

export interface BucketUrl {
  preset: PresetId
  /** Empty for AWS, which needs none. */
  endpoint: string
  bucket: string
  region: string
  /** R2 account id, empty for a jurisdiction endpoint. */
  accountId: string
}

// Anchored on the whole host, so a look-alike domain never matches. Group 1 is a virtual-hosted bucket.
const BUCKET_HOSTS: [PresetId, RegExp][] = [
  [
    'aws',
    /^(?:(.+)\.)?s3(?:[.-](?:dualstack\.)?([a-z]{2}(?:-[a-z]+)+-\d))?\.amazonaws\.com$/,
  ],
  ['b2', /^(?:(.+)\.)?s3\.([a-z]+-[a-z]+-\d{3})\.backblazeb2\.com$/],
  ['wasabi', /^(?:(.+)\.)?s3(?:\.([a-z0-9-]+))?\.wasabisys\.com$/],
  ['spaces', /^(?:(.+)\.)?([a-z]{3}\d)(?:\.cdn)?\.digitaloceanspaces\.com$/],
  ['hetzner', /^(?:(.+)\.)?([a-z]{3}\d)\.your-objectstorage\.com$/],
  ['scaleway', /^(?:(.+)\.)?s3\.([a-z]{2}-[a-z]{3})\.scw\.cloud$/],
  ['ovh', /^(?:(.+)\.)?s3\.([a-z-]+)\.io\.cloud\.ovh\.net$/],
  ['vultr', /^(?:(.+)\.)?([a-z]{3}\d)\.vultrobjects\.com$/],
  ['gcs', /^(?:(.+)\.)?storage\.googleapis\.com$/],
]

const R2_HOST = /^(?:(.+)\.)?r2\.cloudflarestorage\.com$/
const R2_JURISDICTIONS = ['eu', 'fedramp']
const BUCKET_NAME = /^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$/i

function r2Url(labels: string[], path: string): BucketUrl | null {
  const jurisdiction = R2_JURISDICTIONS.includes(labels.at(-1) ?? '')
    ? labels.pop()
    : undefined
  const account = labels.pop()
  if (!account) return null
  const host = [account, jurisdiction, 'r2.cloudflarestorage.com']
  return {
    preset: 'r2',
    endpoint: `https://${host.filter(Boolean).join('.')}`,
    bucket: labels.join('.') || path,
    region: 'auto',
    accountId: jurisdiction ? '' : account,
  }
}

function matchBucketHost(url: URL, path: string): BucketUrl | null {
  const host = url.hostname.toLowerCase()
  const r2 = R2_HOST.exec(host)
  if (r2) return r2Url(r2[1]?.split('.') ?? [], path)
  for (const [preset, pattern] of BUCKET_HOSTS) {
    const m = pattern.exec(host)
    if (!m) continue
    const virtual = m[1] ?? ''
    const origin = virtual ? host.slice(virtual.length + 1) : host
    let region = m[2] ?? ''
    if (preset === 'gcs') region = 'auto'
    if (preset === 'wasabi' && !region) region = 'us-east-1'
    return {
      preset,
      endpoint:
        preset === 'aws' ? '' : `https://${origin.replace('.cdn.', '.')}`,
      bucket: virtual || path,
      region,
      accountId: '',
    }
  }
  // A self-hosted MinIO is only recognized by its host name.
  if (/(^|[.-])minio([.-]|$)/.test(host)) {
    return {
      preset: 'minio',
      endpoint: url.origin,
      bucket: path,
      region: '',
      accountId: '',
    }
  }
  return null
}

/** parseBucketUrl splits a pasted bucket URL of a known provider, or returns null. */
export function parseBucketUrl(text: string): BucketUrl | null {
  const raw = text.trim()
  if (raw === '' || raw.length > 2048 || /\s/.test(raw)) return null
  let out: BucketUrl | null
  if (/^s3:\/\//i.test(raw)) {
    const bucket = raw.slice(5).split('/')[0] ?? ''
    out = bucket
      ? { preset: 'aws', endpoint: '', bucket, region: '', accountId: '' }
      : null
  } else {
    try {
      const url = new URL(raw.includes('://') ? raw : `https://${raw}`)
      if (!/^https?:$/.test(url.protocol) || url.username || url.password)
        return null
      out = matchBucketHost(url, url.pathname.split('/').find(Boolean) ?? '')
    } catch {
      return null
    }
  }
  if (out?.bucket && !BUCKET_NAME.test(out.bucket)) return null
  return out
}
