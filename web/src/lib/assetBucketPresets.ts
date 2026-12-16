import type { AssetServingMode } from '../types/assets'

export type AssetPresetId = 'private' | 'public' | 'cdn'

export interface AssetPreset {
  id: AssetPresetId
  isPublic: boolean
  mode: AssetServingMode
}

// The first entry is the recommended one and equals the dialog's old defaults.
export const ASSET_PRESETS: readonly AssetPreset[] = [
  { id: 'private', isPublic: false, mode: 'direct' },
  { id: 'public', isPublic: true, mode: 'direct' },
  { id: 'cdn', isPublic: false, mode: 'cdn' },
]

export function matchAssetPreset(
  isPublic: boolean,
  mode: AssetServingMode,
): AssetPresetId | null {
  const hit = ASSET_PRESETS.find(
    (p) => p.isPublic === isPublic && p.mode === mode,
  )
  return hit?.id ?? null
}

// ref: dc54875f7aac
