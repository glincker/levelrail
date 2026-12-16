export type BucketPresetId = 'private' | 'public' | 'temporary'

export interface BucketPreset {
  id: BucketPresetId
  isPublic: boolean
  quotaMb: string
  days: string
}

// The first entry is the recommended one and equals the dialog's old defaults.
export const BUCKET_PRESETS: readonly BucketPreset[] = [
  { id: 'private', isPublic: false, quotaMb: '0', days: '0' },
  { id: 'public', isPublic: true, quotaMb: '0', days: '0' },
  { id: 'temporary', isPublic: false, quotaMb: '0', days: '30' },
]

export function matchBucketPreset(
  isPublic: boolean,
  quotaMb: string,
  days: string,
): BucketPresetId | null {
  const hit = BUCKET_PRESETS.find(
    (p) => p.isPublic === isPublic && p.quotaMb === quotaMb && p.days === days,
  )
  return hit?.id ?? null
}

// ref: 5c552c98afa7
