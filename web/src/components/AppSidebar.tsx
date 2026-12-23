import { lazy, Suspense, useEffect, useState } from 'react'
import { CatchBoundary, Link, useRouterState } from '@tanstack/react-router'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { useQuery } from '@tanstack/react-query'
import { cn } from '@/lib/utils'
import { useTranslation } from 'react-i18next'
import { displayVersion } from '../lib/updateBehind'
import { updatesQueryOptions } from '../queries/updates'
import { useBrand } from '../hooks/useBrand'
import { useHasStockWordmark } from '../hooks/useHasStockWordmark'
import { AccountMenu } from './shell/AccountMenu'
import { ShellModeToggle } from './shell/ShellModeToggle'
import { appScopeName, databaseScopeName } from '../lib/sidebarScope'
import { GlobalNav } from './shell/GlobalNav'
import { nextSidebarArea, sidebarArea } from './shell/sidebarArea'
import { scheduleIdle } from '../i18n/prefetch'
import { BrandMarkGlyph } from './BrandMarkGlyph'
import { useRecordRecent } from './shell/useNavPrefs'
import {
  scheduleResetSidebarScroll,
  scheduleScrollActiveNavItem,
} from './shell/scrollActiveNavItem'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Lazy: exactly one of these three renders at a time (mutually exclusive
// by pathname below), so a session that never visits /databases or
// /settings should not pay for their query modules in the eagerly-loaded
// root chunk either.
const loadAppScoped = () =>
  import('./AppScopedSidebar').then((m) => ({ default: m.AppScopedSidebar }))
const loadDatabaseScoped = () =>
  import('./DatabaseScopedSidebar').then((m) => ({
    default: m.DatabaseScopedSidebar,
  }))
const loadSettingsScoped = () =>
  import('./SettingsScopedSidebar').then((m) => ({
    default: m.SettingsScopedSidebar,
  }))
// Lazy: health and upgrade tracking are not needed for first paint.
const VersionFooter = lazy(() =>
  import('./shell/VersionFooter').then((m) => ({ default: m.VersionFooter })),
)
const AppScopedSidebar = lazy(loadAppScoped)
const DatabaseScopedSidebar = lazy(loadDatabaseScoped)
const SettingsScopedSidebar = lazy(loadSettingsScoped)

// Fetch the scoped chunks while idle so switching areas never shows an empty sidebar.
let scopedChunksWarmed = false
function warmScopedSidebars() {
  if (scopedChunksWarmed) return
  scopedChunksWarmed = true
  scheduleIdle(() => {
    void loadAppScoped()
    void loadDatabaseScoped()
    void loadSettingsScoped()
  })
}

// Matches /apps/<name> and any nested path under it, capturing <name>.
// Deliberately excludes the bare /apps list route (no trailing segment)
// so the list page keeps the global nav, only a specific app's detail
// tree switches to the scoped one below.

// Same shape, one level over for Databases (a planned fast-follow:
// Databases' own detail page gets the same treatment once the pattern
// is proven on Apps). The two patterns are mutually exclusive
// by construction, one anchors on /apps/, the other on /databases/, so a
// pathname can never match both, and the checks below stay a simple
// if/else-if rather than needing extra precedence handling.

// Renders one of four nav modes by pathname (global, app-scoped,
// database-scoped, settings-scoped) in a single component so the brand
// header, account footer, and outer chrome stay written once instead of
// duplicated across a parent chooser and per-mode components.
export function AppSidebar() {
  const { t } = useTranslation()
  const brand = useBrand()
  const stockWordmark = useHasStockWordmark()
  const currentVersion = useQuery(updatesQueryOptions()).data?.current_version
  // Collapsed rail shows the mark only, so the version rides in the tooltip.
  const logoTooltip = [
    brand.ShortName || brand.Name,
    currentVersion ? displayVersion(currentVersion) : null,
  ]
    .filter(Boolean)
    .join(' ')
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const scopedAppName = appScopeName(pathname)
  const scopedDatabaseName = databaseScopeName(pathname)
  const [lastArea, setLastArea] = useState(() => sidebarArea(pathname))
  const area = nextSidebarArea(lastArea, pathname)
  if (area !== lastArea) setLastArea(area)
  const isSettingsScoped = area === 'settings'

  // Keep the current page's entry visible in a long sidebar.
  useEffect(() => scheduleScrollActiveNavItem(), [pathname])
  const { openMobile, isMobile, isTablet, state, setTabletOpen } = useSidebar()
  // The tablet overlay closes on navigation and Escape; the outside tap is the scrim.
  useEffect(() => setTabletOpen(false), [pathname, setTabletOpen])
  useEffect(() => {
    if (!isTablet || state !== 'expanded') return undefined
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setTabletOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [isTablet, state, setTabletOpen])
  useEffect(() => {
    if (!isMobile || !openMobile) return undefined
    return scheduleResetSidebarScroll()
  }, [isMobile, openMobile])
  useEffect(warmScopedSidebars, [])
  useRecordRecent(pathname)

  return (
    <Sidebar collapsible="icon" variant="floating">
      {/* The sheet's close controls float over the top right, so the header sits below them. */}
      <SidebarHeader
        className={cn(
          'gap-1 px-2 py-2 group-data-[collapsible=icon]:items-center',
          isMobile && 'pt-11',
        )}
      >
        <div className="flex min-h-11 items-center gap-2 px-2 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0">
          <SidebarMenu className="w-auto shrink-0">
            <SidebarMenuItem>
              <SidebarMenuButton
                render={<Link to="/" />}
                tooltip={logoTooltip}
                aria-label={brand.ShortName || brand.Name}
                className="size-8 cursor-pointer justify-center text-sm font-bold text-foreground data-[slot=sidebar-menu-button]:!p-0"
              >
                {stockWordmark ? (
                  <img
                    src="/favicon.svg"
                    alt=""
                    width={32}
                    height={32}
                    className="size-8"
                  />
                ) : (
                  <BrandMarkGlyph svgWrapperClassName="flex size-8 items-center justify-center [&_svg]:!size-full" />
                )}
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
          <div className="flex min-w-0 flex-1 flex-col group-data-[collapsible=icon]:hidden">
            {/* Mouse shortcut only: the logo is the keyboard and screen reader home link. */}
            <Link
              to="/"
              tabIndex={-1}
              aria-hidden="true"
              className="truncate text-base leading-5 font-semibold tracking-tight"
            >
              <ClipReveal text={brand.ShortName || brand.Name} />
              {brand.ShortName || brand.Name}
            </Link>
            <Suspense fallback={<div className="h-4" />}>
              <VersionFooter />
            </Suspense>
          </div>
        </div>
        <SidebarTrigger
          aria-label={t('shell.toggleSidebar')}
          className="hidden size-9 group-data-[collapsible=icon]:inline-flex"
        />
      </SidebarHeader>

      {/* A missing app or database makes the scoped nav throw; without this the
          root boundary replaced the whole shell with the error card. */}
      <SidebarContent className="[view-transition-name:nav-panel]">
        {scopedAppName ? (
          <CatchBoundary
            getResetKey={() => pathname}
            errorComponent={GlobalNav}
          >
            <Suspense fallback={null}>
              <AppScopedSidebar name={decodeURIComponent(scopedAppName)} />
            </Suspense>
          </CatchBoundary>
        ) : scopedDatabaseName ? (
          <CatchBoundary
            getResetKey={() => pathname}
            errorComponent={GlobalNav}
          >
            <Suspense fallback={null}>
              <DatabaseScopedSidebar
                name={decodeURIComponent(scopedDatabaseName)}
              />
            </Suspense>
          </CatchBoundary>
        ) : isSettingsScoped ? (
          <Suspense fallback={null}>
            <SettingsScopedSidebar />
          </Suspense>
        ) : (
          <GlobalNav />
        )}
      </SidebarContent>

      <SidebarFooter className="gap-0 px-2 pt-1 group-data-[collapsible=icon]:items-center">
        <SidebarMenu>
          {import.meta.env.DEV && <div data-dev-slot="" className="contents" />}
          <SidebarMenuItem>
            <ShellModeToggle />
          </SidebarMenuItem>
          <SidebarMenuItem>
            <AccountMenu
              showCustomize={
                !(scopedAppName || scopedDatabaseName || isSettingsScoped)
              }
            />
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
