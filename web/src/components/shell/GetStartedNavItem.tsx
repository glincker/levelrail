import { Link } from '@tanstack/react-router'
import { useIsDemo } from '@/hooks/useDemo'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { useIsRoot } from '../../hooks/useIsRoot'
import { showGuideEntryPoints, stepCount } from '../../lib/setupGuide'
import { useSetupGuide } from '../../queries/setupGuide'

// Shown until the operator hides the guide or every step is settled.
export function GetStartedNavItem() {
  const { t } = useTranslation('getStarted')
  const isRoot = useIsRoot()
  const isDemo = useIsDemo()
  const { data: guide } = useSetupGuide()
  if (isDemo || !isRoot || !showGuideEntryPoints(guide)) return null
  const { done, total, percent } = stepCount(guide)
  const label = t('chip.steps', { done, total })
  const pct = Math.min(100, Math.max(0, percent))
  return (
    <Link
      to="/"
      hash="quickstart"
      aria-label={`${t('nav.label')}. ${label}`}
      title={label}
      className="group/gs mx-2 mt-1 mb-1 flex flex-col gap-1.5 rounded-md px-2 py-2 text-sidebar-foreground/80 transition-colors duration-150 ease-out hover:bg-sidebar-accent hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring focus-visible:outline-none motion-reduce:transition-none group-data-[collapsible=icon]:mx-auto group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:p-0"
    >
      <span className="flex items-center gap-2 text-sm font-medium">
        <RocketGlassIcon size="1.4em" className="shrink-0" />
        <span className="min-w-0 truncate group-data-[collapsible=icon]:hidden">
          {t('nav.label')}
        </span>
        <span
          data-testid="get-started-count"
          aria-hidden="true"
          className="ml-auto shrink-0 text-xs font-normal whitespace-nowrap text-muted-foreground tabular-nums group-data-[collapsible=icon]:hidden"
        >
          {done}/{total}
        </span>
      </span>
      {/* A 2px SVG bar: the width is an attribute, so no inline style is needed. */}
      <svg
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(pct)}
        width="100%"
        height="2"
        className="block h-0.5 w-full group-data-[collapsible=icon]:hidden"
      >
        <rect width="100%" height="2" rx="1" className="fill-sidebar-border" />
        <rect
          width={`${pct}%`}
          height="2"
          rx="1"
          className="fill-sidebar-ring"
        />
      </svg>
    </Link>
  )
}
