import type { ComponentType } from 'react'
import {
  ArchiveGlassIcon,
  ArrowUpGlassIcon,
  BellGlassIcon,
  BotGlassIcon,
  CodeGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  PackageGlassIcon,
  ServerGlassIcon,
  SettingsGlassIcon,
  ShieldCheckGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import type { SettingsAreaId } from './settingsNav'

/** Entries a closed area shows on the settings page. */
export const AREA_TOP_COUNT = 3

export const AREA_ICONS: Record<
  SettingsAreaId,
  ComponentType<{ className?: string }>
> = {
  general: SettingsGlassIcon,
  deploys: PackageGlassIcon,
  access: UsersGlassIcon,
  security: ShieldCheckGlassIcon,
  developer: CodeGlassIcon,
  ai: BotGlassIcon,
  domains: GlobeGlassIcon,
  backups: ArchiveGlassIcon,
  notifications: BellGlassIcon,
  integrations: GitBranchGlassIcon,
  updates: ArrowUpGlassIcon,
  advanced: ServerGlassIcon,
}

/** Pages opened from another page's list (one per Git host) leave the menus. */
export function menuItems<T extends { under?: string }>(
  items: readonly T[],
): T[] {
  return items.filter((item) => !item.under)
}

/** Longest matching path, so /domains yields to /domains/certificates. */
export function activeSettingsPath(
  pathname: string,
  paths: readonly string[],
): string | undefined {
  return paths
    .filter((p) => pathname === p || pathname.startsWith(`${p}/`))
    .sort((a, b) => b.length - a.length)[0]
}
