import { lazy, Suspense } from 'react'
import { DelayedFallback } from '../components/ui/delayed-fallback'
import { RootFallback } from '../components/ui/shell-skeleton'
import * as React from 'react'
import type { QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  Outlet,
  redirect,
  useRouterState,
} from '@tanstack/react-router'
import { getStoredUsername } from '../lib/authStore'
import { takeExpiredAtBoot } from '../lib/authBoot'
import { readRun } from '../lib/onboardingRun'
import { ONBOARDING_PATH, onboardingTakesOver } from '../lib/onboardingTakeover'
import { isPasswordDue, SET_PASSWORD_PATH } from '../lib/passwordDue'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { brandQueryOptions } from '../queries/brand'
import { demoQueryOptions } from '../queries/demo'
import { shellCacheReady } from '../queries/shell'
import { useIsDemo } from '../hooks/useDemo'
import { startDemoGuard } from '../lib/demoGuardRuntime'
import { DemoAnalytics } from '../components/demo/DemoAnalytics'
import { BrandProvider } from '../components/BrandProvider'
import { useShellMode } from '../hooks/useViewMode'
import { AppSidebar } from '../components/AppSidebar'
import { useShortcuts } from '../hooks/useShortcuts'
import { useChangesStream } from '../hooks/useChangesStream'
import { ThemeProvider } from '../components/ThemeProvider'
import { PreferencesApplier } from '../components/account/PreferencesApplier'
import { AppearanceSyncApplier } from '../components/account/AppearanceSyncApplier'
import { BottomTabBar } from '../components/shell/BottomTabBar'
import { AppHeader } from '../components/shell/AppHeader'
import { BannerStack } from '../components/shell/BannerStack'
import { MAIN_CONTENT_ID, SkipLink } from '../components/shell/SkipLink'
import { RouteAnnouncer } from '../components/shell/RouteAnnouncer'
import { useResetMainScroll } from '../components/shell/useResetMainScroll'
import { SidebarInset, SidebarProvider } from '../components/ui/sidebar'
import { Toaster } from '../components/ui/toast'
import { loadDeferredStyles } from '@/lib/deferredStyles'

const ShellBanner = lazy(() =>
  import('../components/shell/ShellBanner').then((m) => ({
    default: m.ShellBanner,
  })),
)

// The shortcuts overlay is only needed once someone opens it.
// Conditional banners render nothing until data says otherwise, so they stay off the first load.
const CanvasShell = React.lazy(() =>
  import('@/components/canvasShell/CanvasShell').then((m) => ({
    default: m.CanvasShell,
  })),
)
const CanvasOfferCard = React.lazy(() =>
  import('@/components/canvasShell/CanvasOfferCard').then((m) => ({
    default: m.CanvasOfferCard,
  })),
)
const LayoutSync = React.lazy(() => import('@/components/usage/LayoutSync'))
const ShellBanners = React.lazy(
  () => import('../components/shell/ShellBanners'),
)
const ShortcutsSheet = React.lazy(() =>
  import('../components/shell/ShortcutsSheet').then((m) => ({
    default: m.ShortcutsSheet,
  })),
)
const StageOverlay = React.lazy(() =>
  import('../components/StageOverlay').then((m) => ({
    default: m.StageOverlay,
  })),
)
// The tab strip only renders on a few routes, so keep it out of first load.
const NavTabStrip = React.lazy(() =>
  import('../components/shell/NavTabStrip').then((m) => ({
    default: m.NavTabStrip,
  })),
)
// The 2FA nudge only matters for accounts without a second factor, so it stays out of first load.
const InstallCard = React.lazy(() =>
  import('../components/InstallCard').then((m) => ({
    default: m.InstallCard,
  })),
)
const TwoFactorNudge = React.lazy(
  () => import('../components/security/TwoFactorNudge'),
)
const DockPanel = React.lazy(() => import('../components/dock/DockPanel'))
const OnboardingReturn = React.lazy(
  () => import('../components/onboarding/OnboardingReturn'),
)
const GetStartedBubble = React.lazy(
  () => import('../components/getStarted/GetStartedBubble'),
)
// The not-found page pulls in the full nav registry, so it loads only when needed.
// Demo bar, tour and install dialog only matter in demo mode, so keep them out of first load.
const DemoChrome = React.lazy(() =>
  import('../components/demo/DemoChrome').then((m) => ({
    default: m.DemoChrome,
  })),
)

function LazyDemoChrome() {
  const isDemo = useIsDemo()
  // The write guard must not wait for the lazy chrome chunk.
  React.useEffect(() => (isDemo ? startDemoGuard() : undefined), [isDemo])
  if (!isDemo) return null
  return (
    <React.Suspense fallback={null}>
      <DemoChrome />
    </React.Suspense>
  )
}
const RouteNotFound = React.lazy(() => import('../components/RouteNotFound'))

function RootNotFound() {
  return (
    <React.Suspense fallback={<DelayedFallback />}>
      <RouteNotFound />
    </React.Suspense>
  )
}
// Palette code is deferred until first use to keep it out of the first-load budget.
const CommandPalette = React.lazy(() =>
  import('../components/CommandPalette').then((m) => ({
    default: m.CommandPalette,
  })),
)

// Router context carries the QueryClient so every route loader can call
// queryClient.ensureQueryData / ensureInfiniteQueryData without importing
// a module-level singleton. See main.tsx for where this gets populated.
export interface RouterContext {
  queryClient: QueryClient
}

// Routes reachable with no recorded session: /login itself, plus every
// route a visitor reaches by clicking a link in an email while logged
// out, where redirecting to /login would strand them before they ever
// see the page the link pointed at. /reset-password predates this array
// (it was previously compared to on its own); /accept-invite
// (routes/accept-invite.tsx) joins it for the same reason.
const PUBLIC_ROUTE_PATHS = [
  '/login',
  '/forgot-password',
  '/reset-password',
  '/accept-invite',
  '/sign-in-alert',
  '/accept-team-invite',
  '/oauth/complete',
  '/wallboard',
]

export const Route = createRootRouteWithContext<RouterContext>()({
  // Auth guard for the whole route tree. lib/authBoot.ts settles the session
  // before the first render; a later expiry is caught by main.tsx's 401 handler.
  beforeLoad: async ({ location, context: { queryClient } }) => {
    if (
      getStoredUsername() === null &&
      !PUBLIC_ROUTE_PATHS.includes(location.pathname) &&
      !isShareLinkPath(location.pathname)
    ) {
      // Keep the full target so a deep link such as /deploy?repo=... survives sign-in.
      // The hash (first-run #setup= token) rides along on its own, never inside ?redirect=.
      redirect({
        to: '/login',
        hash: location.hash || undefined,
        search: {
          ...(location.pathname === '/'
            ? {}
            : { redirect: location.pathname + location.searchStr }),
          ...(takeExpiredAtBoot() ? { signed_out: 'session' as const } : {}),
        },
        throw: true,
      })
    }
    // The set password wizard comes before anything else, first-run setup included.
    if (location.pathname === SET_PASSWORD_PATH) return
    if (
      getStoredUsername() !== null &&
      isPasswordDue() &&
      !PUBLIC_ROUTE_PATHS.includes(location.pathname) &&
      !isShareLinkPath(location.pathname)
    ) {
      const back = location.pathname + location.searchStr
      redirect({
        to: SET_PASSWORD_PATH,
        hash: location.hash || undefined,
        search: back === '/' ? {} : { redirect: back },
        throw: true,
      })
    }
    if (
      getStoredUsername() !== null &&
      !PUBLIC_ROUTE_PATHS.includes(location.pathname) &&
      !isShareLinkPath(location.pathname) &&
      (await onboardingTakesOver(queryClient, location.pathname))
    ) {
      const next = location.pathname + location.searchStr
      redirect({
        to: ONBOARDING_PATH,
        search: next === '/' ? {} : { next },
        throw: true,
      })
    }
  },
  // Primes brand (GET /api/v1/brand) once per navigation to a route this
  // layout wraps, public and needed before a session exists (the login
  // screen itself). BrandProvider below reads the same cache entry via
  // useSuspenseQuery, so this is the one network call, not two.
  loader: async ({ context: { queryClient } }) => {
    // The shell aggregate (main.tsx) may already be seeding these keys.
    await shellCacheReady()
    // demo probe never throws; awaiting it makes the demo store ready before first paint.
    const [brand] = await Promise.all([
      queryClient.ensureQueryData(brandQueryOptions()),
      queryClient.ensureQueryData(demoQueryOptions()),
    ])
    return brand
  },
  // Root loader pending must keep the shell silhouette, not the bare page spinner.
  pendingComponent: RootFallback,
  component: RootLayout,
  notFoundComponent: RootNotFound,
})

// Thin shell: brand-aware header/nav, <Outlet />. No data fetching of its
// own beyond the loader above: layout routes reuse cached data rather than
// fetching in the component body. Brand hydration and auth-awareness were
// both flagged as deferred work on this file; both land in this pass.
function RootLayout() {
  React.useEffect(loadDeferredStyles, [])
  return (
    <ThemeProvider>
      <BrandProvider>
        <DemoAnalytics />
        <AppShell />
        <Toaster />
      </BrandProvider>
    </ThemeProvider>
  )
}

const TOKEN_LINK_PATHS = ['/accept-invite', '/reset-password', '/wallboard']

// One-time share links carry the token in the path, so match by prefix.
function isShareLinkPath(pathname: string) {
  return pathname.startsWith('/s/') || pathname.startsWith('/secret-request/')
}

// The sidebar shell only applies once a session exists: /login itself
// renders full-bleed with no nav chrome (there is nothing to navigate to
// yet, and the login screen's own centered-card layout, LoginForm.tsx,
// already owns its full viewport). Every other route gets the real
// shadcn sidebar-07/dashboard-01 shape (SidebarProvider > AppSidebar +
// SidebarInset): this replaces the previous flat top-nav bar entirely,
// not an incremental change to it.
function AppShell() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const username = useAuthUsername()
  const onSetPassword = useOnSetPassword()
  if (onSetPassword) return <Outlet />
  // Setup owns the whole screen: nothing of the dashboard mounts or fetches behind it.
  if (username && pathname === ONBOARDING_PATH) {
    return (
      <>
        <PreferencesApplier />
        <AppearanceSyncApplier />
        <Outlet />
      </>
    )
  }
  return <DashboardShell />
}

function useOnSetPassword(): boolean {
  // The match counts too: the wizard stays up while the next page loads.
  return useRouterState({
    select: (s) =>
      s.location.pathname === SET_PASSWORD_PATH ||
      s.matches.some((m) => m.pathname === SET_PASSWORD_PATH),
  })
}

function DashboardShell() {
  const [returning] = React.useState(() => readRun().away !== undefined)
  const username = useAuthUsername()
  useChangesStream(Boolean(username) && !isPasswordDue())
  const [commandPaletteOpen, setCommandPaletteOpen] = React.useState(false)
  const [paletteMounted, setPaletteMounted] = React.useState(false)
  const openPalette = React.useCallback(() => {
    setPaletteMounted(true)
    setCommandPaletteOpen(true)
  }, [])
  // Before the palette chunk mounts, this catches the first Ctrl/Cmd+K; the palette owns the toggle after.
  React.useEffect(() => {
    if (paletteMounted) return
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        openPalette()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [paletteMounted, openPalette])
  const [stageOverlayOpen, setStageOverlayOpen] = React.useState(false)
  const [stageOverlayMounted, setStageOverlayMounted] = React.useState(false)
  const openStageOverlay = React.useCallback(() => {
    setStageOverlayMounted(true)
    setStageOverlayOpen(true)
  }, [])
  const [shortcutsOpen, setShortcutsOpen] = React.useState(false)
  const [shortcutsMounted, setShortcutsMounted] = React.useState(false)
  const openShortcuts = React.useCallback(() => {
    setShortcutsMounted(true)
    setShortcutsOpen(true)
  }, [])
  useShortcuts({
    onOpenStageOverlay: openStageOverlay,
    onShowShortcuts: openShortcuts,
  })
  const canvasShell = useShellMode().mode === 'canvas'
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const hash = useRouterState({ select: (s) => s.location.hash })
  useResetMainScroll(pathname, hash)
  // The rendered match, not the location: the sign-in page stays up while the next route loads.
  const showingLogin = useRouterState({
    select: (s) => s.matches.some((m) => m.routeId === '/login'),
  })

  // Emailed token links keep the bare sign-in layout even with a live session.
  if (
    !username ||
    showingLogin ||
    TOKEN_LINK_PATHS.includes(pathname) ||
    isShareLinkPath(pathname)
  ) {
    return <Outlet />
  }

  return (
    <SidebarProvider className="h-dvh overflow-hidden print:h-auto print:overflow-visible print:[&_[data-slot=sidebar]]:hidden print:[&_nav]:hidden print:[&_[data-slot=sidebar-inset]>header]:hidden">
      <PreferencesApplier />
      <AppearanceSyncApplier />
      {returning ? (
        <React.Suspense fallback={null}>
          <OnboardingReturn />
        </React.Suspense>
      ) : null}
      <SkipLink />
      <RouteAnnouncer pathname={pathname} paused={commandPaletteOpen} />
      {canvasShell ? null : <AppSidebar />}
      {paletteMounted && (
        <React.Suspense fallback={null}>
          <CommandPalette
            open={commandPaletteOpen}
            onOpenChange={setCommandPaletteOpen}
            onShowShortcuts={openShortcuts}
          />
        </React.Suspense>
      )}
      {shortcutsMounted && (
        <React.Suspense fallback={null}>
          <ShortcutsSheet
            open={shortcutsOpen}
            onOpenChange={setShortcutsOpen}
          />
        </React.Suspense>
      )}
      {stageOverlayMounted && (
        <React.Suspense fallback={null}>
          <StageOverlay
            open={stageOverlayOpen}
            onOpenChange={setStageOverlayOpen}
          />
        </React.Suspense>
      )}
      {canvasShell ? (
        <SidebarInset className="min-h-0">
          <React.Suspense fallback={<DelayedFallback />}>
            <CanvasShell onSearch={openPalette} />
          </React.Suspense>
        </SidebarInset>
      ) : (
        <SidebarInset className="min-h-0">
          <LazyDemoChrome />
          <AppHeader onSearch={openPalette} />
          <BannerStack>
            <Suspense fallback={null}>
              <ShellBanner />
            </Suspense>
            <React.Suspense fallback={null}>
              <ShellBanners />
            </React.Suspense>
            <React.Suspense fallback={null}>
              <InstallCard />
              <TwoFactorNudge />
            </React.Suspense>
            <React.Suspense fallback={null}>
              <CanvasOfferCard onHome={pathname === '/'} />
            </React.Suspense>
          </BannerStack>
          <React.Suspense fallback={null}>
            <LayoutSync />
          </React.Suspense>
          <main
            id={MAIN_CONTENT_ID}
            tabIndex={-1}
            className="relative mr-[var(--dock-push-r,0px)] mb-[var(--dock-push-b,0px)] min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-32 outline-none [view-transition-name:page-content] md:px-(--glinr-page-pad-x) md:pt-6 md:pb-32 print:overflow-visible print:p-0"
          >
            <div
              aria-hidden="true"
              data-main-sentinel=""
              className="pointer-events-none absolute top-0 left-0 h-px w-px"
            />
            <div className="mx-auto w-full min-w-0 max-w-(--glinr-content-max) has-[[data-page-width=full]]:max-w-none has-[[data-page-width=wide]]:max-w-(--glinr-content-max-wide)">
              <div className="mb-4 empty:hidden"></div>
              <div className="mb-4 border-b border-border empty:hidden">
                <React.Suspense fallback={null}>
                  <NavTabStrip />
                </React.Suspense>
              </div>
              <React.Suspense fallback={<DelayedFallback />}>
                <Outlet />
              </React.Suspense>
            </div>
          </main>
          <React.Suspense fallback={null}>
            <DockPanel />
            <GetStartedBubble />
          </React.Suspense>
          <BottomTabBar />
        </SidebarInset>
      )}
    </SidebarProvider>
  )
}
