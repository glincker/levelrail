// Mirrors the server allowlists so the form explains a bad value before saving.
// The server stays the authority and validates again.

import type { BuildPatch, BuildPatchesPayload } from './buildPatchesForm'

export interface BuildSettings {
  builder: string
  dockerfile_path: string
  base_directory?: string
  target: string
  no_cache: boolean
  provider: string
  has_git_source: boolean
  providers: string[]
  max_value_bytes: number
  updated_at?: string
  dockerfile_override?: string
  patches?: BuildPatch[]
  override_max_bytes?: number
  patch_max_count?: number
  patch_max_bytes?: number
  platforms?: string[] | null
  platform_choices?: string[] | null
  platforms_blocked?: string
}

export interface BuildSettingsDraft {
  builder: string
  dockerfile_path: string
  target: string
  no_cache: boolean
  provider: string
  /** One image for every CPU type in platform_choices. */
  all_platforms: boolean
}

export type BuildSettingsPayload = Partial<
  Omit<BuildSettingsDraft, 'all_platforms'>
> & { platforms?: string[] } & BuildPatchesPayload

export type BuildSettingsError =
  'tooLong' | 'targetCharset' | 'pathRelative' | 'provider'

export const BUILDERS = ['dockerfile', 'railpack', 'static'] as const

const TARGET_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/

function buildsAllPlatforms(s: BuildSettings): boolean {
  return (s.platforms ?? []).length > 0
}

export function draftFrom(s: BuildSettings): BuildSettingsDraft {
  return {
    builder: s.builder,
    dockerfile_path: s.dockerfile_path,
    target: s.target,
    no_cache: s.no_cache,
    provider: s.provider,
    all_platforms: buildsAllPlatforms(s),
  }
}

/** The Dockerfile a build of this draft reads, relative to the repository root. */
export function dockerfileOf(d: BuildSettingsDraft, s: BuildSettings): string {
  const path = d.dockerfile_path.trim()
  if (path !== '') return path.replace(/^(\.\/)+/, '')
  return s.base_directory ? `${s.base_directory}/Dockerfile` : 'Dockerfile'
}

/** A replaced or patched Dockerfile can have other stages than the one in the repository. */
export function usesRepoDockerfile(
  d: BuildSettingsDraft,
  s: BuildSettings,
): boolean {
  return (
    s.has_git_source &&
    d.builder === 'dockerfile' &&
    !s.dockerfile_override &&
    (s.patches ?? []).length === 0
  )
}

export function validateDraft(
  d: BuildSettingsDraft,
  s: BuildSettings,
): Partial<Record<keyof BuildSettingsDraft, BuildSettingsError>> {
  const errors: Partial<Record<keyof BuildSettingsDraft, BuildSettingsError>> =
    {}
  const max = s.max_value_bytes
  const path = d.dockerfile_path.trim()
  const target = d.target.trim()
  if (path.length > max) errors.dockerfile_path = 'tooLong'
  else if (
    path.startsWith('/') ||
    path.split('/').some((part) => part === '..')
  )
    errors.dockerfile_path = 'pathRelative'
  if (target.length > max) errors.target = 'tooLong'
  else if (target !== '' && !TARGET_PATTERN.test(target))
    errors.target = 'targetCharset'
  if (d.provider !== '' && !s.providers.includes(d.provider))
    errors.provider = 'provider'
  return errors
}

// Only changed keys go out, so the server audit row names exactly what changed.
export function savePayload(
  d: BuildSettingsDraft,
  s: BuildSettings,
): BuildSettingsPayload {
  const out: BuildSettingsPayload = {}
  if (d.target.trim() !== s.target) out.target = d.target.trim()
  if (d.provider !== s.provider) out.provider = d.provider
  if (d.no_cache !== s.no_cache) out.no_cache = d.no_cache
  if (d.all_platforms !== buildsAllPlatforms(s))
    out.platforms = d.all_platforms ? (s.platform_choices ?? []) : []
  if (s.has_git_source) {
    if (d.builder !== s.builder) out.builder = d.builder
    if (d.dockerfile_path.trim() !== s.dockerfile_path)
      out.dockerfile_path = d.dockerfile_path.trim()
  }
  return out
}
