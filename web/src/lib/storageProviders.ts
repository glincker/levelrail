import type { PresetId } from '../components/backups/targetPresets'
import type { StoragePreset } from '../types/storage'

// Logo ids resolve through TEMPLATE_LOGO_LOADERS (lib/templateLogos.ts).
const PRESET_LOGO: Record<StoragePreset, string | undefined> = {
  aws: 'aws-s3',
  r2: 'cloudflare',
  b2: 'backblaze',
  minio: 'minio',
  wasabi: 'wasabi',
  gcs: 'google-cloud-storage',
  oracle: undefined,
  custom: undefined,
}

export function logoIdForStoragePreset(
  preset: StoragePreset,
): string | undefined {
  return PRESET_LOGO[preset]
}

export const STORAGE_PRESET_LABEL: Record<StoragePreset | PresetId, string> = {
  aws: 'AWS S3',
  r2: 'Cloudflare R2',
  b2: 'Backblaze B2',
  minio: 'MinIO',
  wasabi: 'Wasabi',
  gcs: 'Google Cloud Storage',
  oracle: 'Oracle Cloud',
  custom: 'S3 compatible',
  spaces: 'DigitalOcean Spaces',
  hetzner: 'Hetzner',
  scaleway: 'Scaleway',
  ovh: 'OVHcloud',
  vultr: 'Vultr',
  local: 'S3',
}
