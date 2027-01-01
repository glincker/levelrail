import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { loadDeferredStyles } from '@/lib/deferredStyles'
import '@/styles/material.css'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import { SidebarTrigger } from '@/components/ui/sidebar'
import { Kbd } from '@/components/kit/Kbd'
import { ScopePicker } from '../environments/ScopePicker'
import { useEnvironmentScope } from '@/lib/environmentScope'
import { useProjectScope } from '@/lib/projectScope'
import { useTeamScope } from '@/lib/teamScope'
import { cn } from '@/lib/utils'
import { CliModal } from '../cli/CliModal'
import { CliStatusBadge } from '../cli/CliStatusBadge'
import { DeployingNowButton } from './DeployingNowButton'
import { HeaderOverflow, HeaderUtilities } from './HeaderOverflow'
import { HeaderLanguageSelect } from '../language/HeaderLanguageSelect'
import { InboxBadge } from './InboxBadge'
import { NotificationCenter } from './NotificationCenter'
import { StatusChip } from './StatusChip'
import { isMacPlatform } from '@/lib/platform'
import { usePageTitle } from './pageTitleStore'
import { useMainScrolled } from './useMainScrolled'
import { ClipReveal } from '@/components/ui/ClipReveal'

const isMac = isMacPlatform()

// Breakpoints are container queries on the header's own width, not the
// viewport: the open sidebar takes 16rem, so a 768px window leaves ~512px.
// Search is icon-only under @xl, What's new appears at @md, and the
// scope picker sits on its own row until @6xl (phones: only while filtered).
export function AppHeader({ onSearch }: { onSearch: () => void }) {
  const { t } = useTranslation()
  const scrolled = useMainScrolled()
  const pageTitle = usePageTitle()
  const teamId = useTeamScope().team
  const projectId = useProjectScope()
  const environmentId = useEnvironmentScope()
  // An active filter stays on screen on phones too, so it can be seen and cleared.
  const scoped = teamId !== '' || projectId !== '' || environmentId !== ''
  useEffect(loadDeferredStyles, [])

  return (
    <>
      <header
        aria-label={t('shell.topBar')}
        data-scrolled={scrolled}
        className="@container group/bar sticky top-0 z-30 shrink-0"
      >
        <div
          aria-hidden="true"
          data-slot="bar-surface"
          className="absolute inset-0 border-b border-border bg-background transition-shadow duration-150 group-data-[scrolled=true]/bar:shadow-sm motion-reduce:transition-none"
        />
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 shadow-header transition-opacity duration-150 not-group-data-[scrolled=true]/bar:opacity-0 motion-reduce:transition-none"
        />
        <div
          className={cn(
            'relative flex min-h-14 look-glass:min-h-(--glinr-bar-h) flex-wrap items-center gap-x-1 gap-y-2 px-3 py-2 @xl:gap-x-2 @xl:px-4 @6xl:flex-nowrap @6xl:py-0',
            !scoped && '@max-md:flex-nowrap',
          )}
        >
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
              <ClipReveal text={t('shell.search.placeholder')} />
              {t('shell.search.placeholder')}
            </span>
            <span className="hidden @xl:inline-flex">
              <Kbd keys={[isMac ? '⌘' : 'Ctrl', 'K']} />
            </span>
          </Button>
          <div
            className={cn(
              'order-last w-full empty:hidden @6xl:order-none @6xl:w-auto @6xl:shrink-0',
              !scoped && 'max-sm:hidden @max-md:hidden',
            )}
          >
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
            <div className="flex shrink-0 items-center gap-2 max-sm:hidden @max-md:hidden @xl:gap-2.5">
              <CliStatusBadge />
            </div>
            <DeployingNowButton />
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
