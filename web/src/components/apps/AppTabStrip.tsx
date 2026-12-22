import type { ComponentType, SVGProps } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  ChevronDownIcon,
  GlobeGlassIcon,
  RocketGlassIcon,
  SlidersHorizontalGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { AppTabGroupId } from '@/lib/appTabGroups'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { BetaBadge } from '../BetaBadge'
import {
  MORE_CLASS,
  TAB_CLASS,
  TabOverflowMenu,
} from '../shell/TabOverflowMenu'
import { useOverflowTabs } from '../shell/useOverflowTabs'
import { useAppTabs } from './useAppTabs'
import { TruncatedText } from '@/components/ui/TruncatedText'

type GroupIcon = ComponentType<SVGProps<SVGSVGElement> & { size?: number }>

const GROUP_ICONS: Record<AppTabGroupId, GroupIcon> = {
  deploy: RocketGlassIcon,
  traffic: GlobeGlassIcon,
  config: SlidersHorizontalGlassIcon,
  observe: ActivityGlassIcon,
}

const FOCUS =
  'outline-none focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:ring-offset-0'

/** One row: a section menu, then the pages of that section as tabs. */
export function AppTabStrip({ name }: { name: string }) {
  const { t } = useTranslation('common')
  const tabs = useAppTabs(name)
  const current = tabs.groups.find((g) => g.id === tabs.activeGroup)
  const label = (id: AppTabGroupId) => t(`appTabs.groups.${id}`)
  const CurrentIcon = current ? GROUP_ICONS[current.id] : null
  const items = current?.items ?? []
  const tabBody = (item: (typeof items)[number]) => (
    <>
      <span aria-hidden="true" className="inline-flex shrink-0 [&_svg]:size-4">
        {item.icon}
      </span>
      <TruncatedText
        as="span"
        text={t(`appTabs.items.${item.slug}`, { defaultValue: item.label })}
        className="truncate"
      />
      {item.beta ? <BetaBadge /> : null}
    </>
  )
  const { hostRef, measureRef, visible } = useOverflowTabs(
    `${current?.id ?? ''}|${items.map((i) => t(`appTabs.items.${i.slug}`, { defaultValue: i.label })).join('|')}`,
    items.findIndex((i) => i.slug === tabs.activeSlug),
  )
  const shown = items.map((_, i) => visible === null || visible.has(i))

  return (
    <div className="min-w-0" data-slot="app-tab-strip">
      <div className="flex min-w-0 items-center gap-2 border-b border-border">
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label={t('appTabs.sections')}
            className={cn(
              'my-1 flex shrink-0 items-center gap-1.5 rounded-md bg-muted px-2.5 py-1.5 text-sm font-medium text-foreground transition-colors hover:bg-muted/70',
              FOCUS,
            )}
          >
            {CurrentIcon ? <CurrentIcon size={16} aria-hidden="true" /> : null}
            {current ? label(current.id) : t('appTabs.sections')}
            <ChevronDownIcon
              size={14}
              className="text-muted-foreground"
              aria-hidden="true"
            />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="min-w-44">
            {tabs.groups.map((g) => {
              const first = g.items[0]
              if (!first) return null
              const Icon = GROUP_ICONS[g.id]
              return (
                <DropdownMenuLinkItem
                  key={g.id}
                  render={<Link to={first.to} params={{ name }} />}
                  className={cn(g.id === tabs.activeGroup && 'bg-muted')}
                >
                  <Icon size={16} aria-hidden="true" />
                  {label(g.id)}
                </DropdownMenuLinkItem>
              )
            })}
            {tabs.isStatic ? (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  onClick={() => {
                    tabs.setShowAll(!tabs.showAll)
                  }}
                >
                  {tabs.showAll
                    ? t('appTabs.showLess')
                    : t('appTabs.showAll', { count: tabs.hiddenCount })}
                </DropdownMenuItem>
              </>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
        {current ? (
          <div
            ref={hostRef}
            data-slot="app-tab-scroller"
            className="relative min-w-0 flex-1"
          >
            <nav
              aria-label={t('appTabs.pages', { section: label(current.id) })}
              className="flex min-w-0 gap-1 overflow-hidden pb-px"
            >
              {items.map((item, i) => {
                if (!shown[i]) return null
                const active = item.slug === tabs.activeSlug
                return (
                  <Link
                    key={item.id}
                    to={item.to}
                    params={{ name }}
                    aria-current={active ? 'page' : undefined}
                    className={cn(
                      TAB_CLASS,
                      active && 'min-w-0 shrink',
                      '-mb-px transition-colors',
                      FOCUS,
                      active
                        ? 'border-state-accent text-foreground'
                        : 'border-transparent text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {tabBody(item)}
                  </Link>
                )
              })}
              <TabOverflowMenu
                focusClass={FOCUS}
                entries={items.flatMap((item, i) =>
                  shown[i]
                    ? []
                    : [
                        {
                          key: item.id,
                          label: t(`appTabs.items.${item.slug}`, {
                            defaultValue: item.label,
                          }),
                          render: <Link to={item.to} params={{ name }} />,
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
                <span key={item.id} className={TAB_CLASS}>
                  {tabBody(item)}
                </span>
              ))}
              <span className={MORE_CLASS}>
                {t('appTabs.more')}
                <ChevronDownIcon size={14} />
              </span>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  )
}
