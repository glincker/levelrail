import type { ComponentType, SVGProps } from 'react'
import {
  BlockStorageGlassIcon,
  FolderGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { backupTargetBrand, storagePresetBrand } from '../lib/providerBrands'
import type { BackupProvider } from '../types/backupTarget'
import type { StoragePreset } from '../types/storage'
import { BrandTile, type BrandTileSize } from './BrandLogoBadge'

type Glyph = ComponentType<SVGProps<SVGSVGElement>>

// Providers with no brand mark get a neutral glyph, never a bare initial.
const PROVIDER_GLYPH: Partial<Record<BackupProvider, Glyph>> = {
  custom: BlockStorageGlassIcon,
  azure: BlockStorageGlassIcon,
  webdav: FolderGlassIcon,
  sftp: TerminalGlassIcon,
  local: FolderGlassIcon,
  share: BlockStorageGlassIcon,
}

export function StoragePresetTile({
  preset,
  label,
  size = 'xs',
}: Readonly<{
  preset: StoragePreset
  label: string
  size?: 'xs' | 'sm'
}>) {
  const name = storagePresetBrand(preset)
  return (
    <BrandTile name={name} label={label} size={size}>
      {name ? undefined : (
        <BlockStorageGlassIcon
          className={size === 'xs' ? 'size-3.5' : 'size-5'}
          aria-hidden="true"
        />
      )}
    </BrandTile>
  )
}

export function BackupProviderTile({
  provider,
  endpoint,
  label,
  size = 'xs',
}: Readonly<{
  provider: BackupProvider
  endpoint?: string
  label: string
  size?: BrandTileSize
}>) {
  const name = backupTargetBrand(provider, endpoint)
  const Glyph = PROVIDER_GLYPH[provider]
  return (
    <BrandTile name={name} label={label} size={size}>
      {!name && Glyph ? (
        <Glyph className="size-3.5" aria-hidden="true" />
      ) : undefined}
    </BrandTile>
  )
}
