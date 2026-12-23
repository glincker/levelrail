import { appScopeName, databaseScopeName } from '../../lib/sidebarScope'
import { GLOBAL_NAV_GROUPS, isGlobalItemActive } from './navModel'

export type SidebarArea = 'global' | 'app' | 'database' | 'settings'

const SETTINGS_SCOPE_PATTERN = /^\/settings(\/|$)/
// Settings menu entries that live outside /settings (lib/settingsNav.ts).
const SETTINGS_LINKED_PATTERN = /^\/(domains|migrate|security)(\/|$)/

// A page both menus list keeps the settings menu when it was opened from there.
export function nextSidebarArea(
  current: SidebarArea,
  pathname: string,
): SidebarArea {
  const linked =
    SETTINGS_SCOPE_PATTERN.test(pathname) ||
    SETTINGS_LINKED_PATTERN.test(pathname)
  return current === 'settings' && linked ? 'settings' : sidebarArea(pathname)
}

// Which sidebar a path shows. Pages the main nav lists (registry, IAM...) live
// under /settings but keep the main sidebar, so opening one never swaps it.
export function sidebarArea(pathname: string): SidebarArea {
  if (appScopeName(pathname) !== undefined) return 'app'
  if (databaseScopeName(pathname) !== undefined) return 'database'
  // The organization detail page lives under Settings > Organizations.
  if (pathname.startsWith('/organizations/')) return 'settings'
  const ownedByGlobalNav = GLOBAL_NAV_GROUPS.some((g) =>
    g.items.some((i) => isGlobalItemActive(pathname, i)),
  )
  return SETTINGS_SCOPE_PATTERN.test(pathname) && !ownedByGlobalNav
    ? 'settings'
    : 'global'
}
