import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { loadDeferredStyles } from '@/lib/deferredStyles'
import '@/styles/material.css'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import { SidebarTrigger } from '@/components/ui/sidebar'
import { Kbd } from '@/components/kit/Kbd'
import { LazyTeamSwitcher } from '../teams/LazyTeamSwitcher'
import { ScopePicker } from '../environments/ScopePicker'
import { CliModal } from '../cli/CliModal'
import { CliStatusBadge } from '../cli/CliStatusBadge'
import { HeaderOverflow, HeaderUtilities } from './HeaderOverflow'
import { HeaderLanguageSelect } from '../language/HeaderLanguageSelect'
import { InboxBadge } from './InboxBadge'
import { NotificationCenter } from './NotificationCenter'
import { StatusChip } from './StatusChip'
import { isMacPlatform } from '@/lib/platform'
import { usePageTitle } from './pageTitleStore'
import { useMainScrolled } from './useMainScrolled'

const isMac = isMacPlatform()

// Breakpoints are container queries on the header's own width, not the
// viewport: the open sidebar takes 16rem, so a 768px window leaves ~512px.
// Search is icon-only under @xl, What's new appears at @md, and the
// environment switcher sits on its own row until @6xl.
export function AppHeader({ onSearch }: { onSearch: () => void }) {
  const { t } = useTranslation()
  const scrolled = useMainScrolled()
  const pageTitle = usePageTitle()
  useEffect(loadDeferredStyles, [])

  return (
    <>
      <div
        aria-hidden="true"
        data-main-sentinel=""
        className="pointer-events-none absolute top-0 left-0 h-px w-px"
      />
      <header
        aria-label={t('shell.topBar')}
        data-scrolled={scrolled}
        className="@container group/bar sticky top-0 z-30 shrink-0"
      >
        <div
          aria-hidden="true"
          data-slot="bar-surface"
          className="absolute inset-0 origin-top border-b border-border bg-background transition-transform duration-150 group-data-[scrolled=true]/bar:@6xl:scale-y-90 motion-reduce:transition-none"
        />
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 shadow-header transition-opacity duration-150 not-group-data-[scrolled=true]/bar:opacity-0 motion-reduce:transition-none"
        />
        <div className="relative flex min-h-14 look-glass:min-h-(--glinr-bar-h) flex-wrap items-center gap-x-1 gap-y-2 px-3 py-2 @max-md:flex-nowrap @xl:gap-x-2 @xl:px-4 @6xl:flex-nowrap @6xl:py-0 @6xl:transition-transform @6xl:duration-150 motion-reduce:transition-none group-data-[scrolled=true]/bar:@6xl:-translate-y-1">
          <SidebarTrigger
            className="-ml-1 @max-md:size-10"
            aria-label={t('shell.toggleSidebar')}
          />
          <Separator
            orientation="vertical"
            className="mr-1 hidden h-4 data-vertical:self-center @xl:mr-2 @xl:block"
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="banner-edge relative h-9 min-w-9 shrink rounded-full border-transparent bg-card/60 text-muted-foreground backdrop-blur-xl @max-xl:w-9 @max-md:size-10 @max-xl:justify-center @max-xl:px-0 @xl:w-52 @xl:min-w-28 @xl:justify-start @xl:px-4 @6xl:w-64 @7xl:w-80"
            aria-label={t('shell.search.label')}
            aria-keyshortcuts="Control+K Meta+K"
            onClick={onSearch}
          >
            <SearchGlassIcon size="1.4em" />
            <span className="hidden flex-1 truncate text-left @xl:inline">
              {t('shell.search.placeholder')}
            </span>
            <span className="hidden @xl:inline-flex">
              <Kbd keys={[isMac ? '⌘' : 'Ctrl', 'K']} />
            </span>
          </Button>
          <div className="order-last w-full empty:hidden @max-md:hidden @6xl:order-none @6xl:w-auto @6xl:shrink-0">
            <ScopePicker />
          </div>
          {pageTitle ? (
            <span
              aria-hidden="true"
              className="hidden min-w-0 max-w-64 flex-1 basis-0 truncate text-sm font-medium text-foreground opacity-0 transition-opacity duration-150 group-data-[scrolled=true]/bar:opacity-100 motion-reduce:transition-none @6xl:block"
            >
              {pageTitle}
            </span>
          ) : null}
          <div className="ml-auto flex shrink-0 items-center gap-2">
            <div className="flex shrink-0 items-center gap-2 @max-md:hidden @xl:gap-2.5">
              <LazyTeamSwitcher />
              <CliStatusBadge />
            </div>
            <StatusChip />
            <div className="flex items-center rounded-full @md:border @md:border-border @md:bg-background">
              <InboxBadge />
              <div className="flex items-center @max-md:hidden">
                <NotificationCenter />
              </div>
            </div>
            <HeaderLanguageSelect className="@max-md:hidden" />
            <HeaderUtilities />
            <HeaderOverflow />
          </div>
        </div>
      </header>
      <CliModal />
    </>
  )
}
