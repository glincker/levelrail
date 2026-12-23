import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronDownIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { PlatformTabTo } from '@/lib/platformSettingsIndex'
import type { GlobalTo } from './navModel'
import { TAB_CLASS, MORE_CLASS, TabOverflowMenu } from './TabOverflowMenu'
import { useOverflowTabs } from './useOverflowTabs'
import { ClipReveal } from '@/components/ui/ClipReveal'

export interface SectionTabItem {
  to: GlobalTo | PlatformTabTo
  label: string
  active: boolean
}

/** SectionTabs links sibling routes under one sidebar entry. Each tab is a real route, so this is a nav, not a tablist. Tabs that do not fit move into a More menu. */
export function SectionTabs({
  ariaLabel,
  items,
}: {
  ariaLabel: string
  items: readonly SectionTabItem[]
}) {
  const { t } = useTranslation('common')
  const activeIndex = items.findIndex((i) => i.active)
  const { hostRef, measureRef, visible } = useOverflowTabs(
    items.map((i) => i.label).join('|'),
    activeIndex,
  )
  const shown = items.map((_, i) => visible === null || visible.has(i))
  return (
    <div ref={hostRef} className="relative w-full min-w-0 flex-1">
      <nav
        aria-label={ariaLabel}
        data-slot="section-tabs"
        className="-mb-px flex gap-1 overflow-hidden pb-px"
      >
        {items.map((item, i) =>
          shown[i] ? (
            <Link
              key={item.to}
              to={item.to}
              aria-current={item.active ? 'page' : undefined}
              className={cn(
                TAB_CLASS,
                item.active && 'min-w-0 shrink',
                '-mb-px outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/60',
                item.active
                  ? 'border-state-active-bar text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              <span className="truncate">
                <ClipReveal text={item.label} />
                {item.label}
              </span>
            </Link>
          ) : null,
        )}
        <TabOverflowMenu
          focusClass="outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
          entries={items.flatMap((item, i) =>
            shown[i]
              ? []
              : [
                  {
                    key: item.to,
                    label: item.label,
                    render: <Link to={item.to} />,
                  },
                ],
          )}
        />
      </nav>
      <div
        ref={measureRef}
        aria-hidden="true"
        className="pointer-events-none invisible absolute top-0 left-0 flex h-0 gap-1 overflow-hidden"
      >
        {items.map((item) => (
          <span key={item.to} className={TAB_CLASS}>
            {item.label}
          </span>
        ))}
        <span className={MORE_CLASS}>
          {t('appTabs.more')}
          <ChevronDownIcon size={14} />
        </span>
      </div>
    </div>
  )
}
