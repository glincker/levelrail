import { parseEnvBlock } from '../../lib/envParse'
import type { StorageProvider, StoragePreset } from '../../types/storage'
import { parseBucketUrl, type BucketUrl } from './targetPresets'

export interface StoragePaste {
  accessKeyId: string
  secretAccessKey: string
  region: string
  bucket: string
  endpoint: string
  url: BucketUrl | null
}

const KEYS = {
  accessKeyId: ['aws_access_key_id', 's3_access_key_id', 'access_key_id'],
  secretAccessKey: [
    'aws_secret_access_key',
    's3_secret_access_key',
    'secret_access_key',
  ],
  region: ['aws_region', 'aws_default_region', 's3_region', 'region'],
  bucket: ['aws_s3_bucket', 's3_bucket', 'aws_bucket', 'bucket_name'],
  endpoint: [
    'aws_endpoint_url_s3',
    'aws_endpoint_url',
    's3_endpoint',
    'endpoint_url',
  ],
} as const

/** parseStoragePaste reads a credential snippet in any order, or a bucket URL. */
export function parseStoragePaste(text: string): StoragePaste | null {
  const env = new Map<string, string>()
  for (const { key, value } of parseEnvBlock(text)) {
    env.set(key.toLowerCase(), value.trim())
  }
  const pick = (names: readonly string[]) =>
    names.map((n) => env.get(n)).find((v) => v) ?? ''
  const endpoint = pick(KEYS.endpoint)
  const out: StoragePaste = {
    accessKeyId: pick(KEYS.accessKeyId),
    secretAccessKey: pick(KEYS.secretAccessKey),
    region: pick(KEYS.region),
    bucket: pick(KEYS.bucket),
    endpoint: /^https?:\/\/[^/\s@]+/i.test(endpoint) ? endpoint : '',
    url: null,
  }
  if (out.accessKeyId || out.secretAccessKey || out.endpoint) {
    out.url = out.endpoint ? parseBucketUrl(out.endpoint) : null
    return out
  }
  const url = parseBucketUrl(text)
  return url ? { ...out, url } : null
}

export interface StoragePastePlan {
  /** Null keeps the chosen provider. */
  preset: StoragePreset | null
  values: Partial<{
    bucket: string
    region: string
    endpoint: string
    accountId: string
    accessKeyId: string
    secretAccessKey: string
  }>
}

const OWN_PRESETS: StoragePreset[] = [
  'aws',
  'r2',
  'b2',
  'wasabi',
  'gcs',
  'minio',
]

function wantedPreset(paste: StoragePaste): StoragePreset | null {
  const { url } = paste
  if (!url) return paste.endpoint ? 'custom' : null
  // A jurisdiction R2 endpoint cannot be built from an account id.
  if (url.preset === 'r2' && !url.accountId) return 'custom'
  return OWN_PRESETS.find((p) => p === url.preset) ?? 'custom'
}

/** planStoragePaste fits a paste to the presets this server offers, or returns null. */
export function planStoragePaste(
  paste: StoragePaste,
  providers: readonly StorageProvider[],
): StoragePastePlan | null {
  const has = (id: StoragePreset) => providers.find((p) => p.id === id)
  let preset = wantedPreset(paste)
  if (preset && !has(preset)) preset = has('custom') ? 'custom' : null
  if (!preset && (paste.url || paste.endpoint)) return null

  const values: StoragePastePlan['values'] = {}
  const bucket = paste.bucket || paste.url?.bucket
  const region = paste.region || paste.url?.region
  if (bucket) values.bucket = bucket
  if (region) values.region = region
  if (paste.accessKeyId) values.accessKeyId = paste.accessKeyId
  if (paste.secretAccessKey) values.secretAccessKey = paste.secretAccessKey
  if (preset) {
    const provider = has(preset)
    values.endpoint = provider?.needs_endpoint
      ? paste.endpoint || paste.url?.endpoint || ''
      : ''
    values.accountId = provider?.needs_account_id
      ? (paste.url?.accountId ?? '')
      : ''
  }
  return { preset, values }
}

// ref: e1cce1275836
