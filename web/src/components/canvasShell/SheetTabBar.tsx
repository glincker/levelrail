import { useCallback, useEffect, useRef, useState } from 'react'
import { EllipsisGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type { SheetTab } from './resourceSheetTabs'
import { scrollToReveal, tabsOutOfView } from './sheetTabOverflow'

// Matches the 1.5rem edge fade in TabsList so the active tab is never under the mask.
const FADE_PAD = 24

// One scrollable row (edge fades come from TabsList) plus an all-tabs menu once anything is cut off.
export function SheetTabBar({
  tabs,
  active,
  onTab,
}: {
  tabs: SheetTab[]
  active: SheetTab
  onTab: (tab: SheetTab) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const wrap = useRef<HTMLDivElement>(null)
  const [hidden, setHidden] = useState<boolean[]>([])

  const list = useCallback(
    () => wrap.current?.querySelector<HTMLElement>('[data-slot="tabs-list"]'),
    [],
  )
  const measure = useCallback(() => {
    const el = list()
    if (!el) return
    const base = el.getBoundingClientRect().left - el.scrollLeft
    const spans = Array.from(
      el.querySelectorAll<HTMLElement>('[role="tab"]'),
    ).map((tab) => {
      const r = tab.getBoundingClientRect()
      return { left: r.left - base, right: r.right - base }
    })
    const next = tabsOutOfView(
      spans,
      el.scrollLeft,
      el.scrollLeft + el.clientWidth,
    )
    setHidden((prev) =>
      prev.length === next.length && prev.every((v, i) => v === next[i])
        ? prev
        : next,
    )
  }, [list])

  const reveal = useCallback(() => {
    const el = list()
    const tab = el?.querySelector<HTMLElement>('[data-active]')
    if (!el || !tab) return
    const base = el.getBoundingClientRect().left - el.scrollLeft
    const r = tab.getBoundingClientRect()
    const to = scrollToReveal(
      { left: r.left - base, right: r.right - base },
      el.scrollLeft,
      el.scrollLeft + el.clientWidth,
      FADE_PAD,
    )
    if (to !== el.scrollLeft) el.scrollLeft = to
  }, [list])

  useEffect(() => {
    const el = list()
    if (!el) return
    el.addEventListener('scroll', measure, { passive: true })
    // The sheet animates its width in, so re-reveal the active tab when the list settles.
    const ro =
      typeof ResizeObserver === 'undefined'
        ? null
        : new ResizeObserver(() => {
            reveal()
            measure()
          })
    ro?.observe(el)
    return () => {
      el.removeEventListener('scroll', measure)
      ro?.disconnect()
    }
  }, [list, measure, reveal, tabs.length])

  // The active tab can change from the menu or a link, so reveal it each time.
  useEffect(() => {
    reveal()
  }, [active, reveal])

  return (
    <div ref={wrap} className="flex min-w-0 items-center gap-1">
      <TabsList
        aria-label={t('sheet.tabsLabel')}
        className="min-w-0 flex-1 justify-start group-data-horizontal/tabs:max-md:h-11 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        {tabs.map((id) => (
          <TabsTrigger
            key={id}
            value={id}
            className="max-md:min-h-11 max-md:px-3"
          >
            {t(`sheet.tab.${id}`)}
          </TabsTrigger>
        ))}
      </TabsList>
      {hidden.some(Boolean) ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('sheet.allTabs')}
                title={t('sheet.allTabs')}
                className="shrink-0 max-md:size-11"
              />
            }
          >
            <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {tabs.map((id) => (
              <DropdownMenuItem
                key={id}
                aria-current={id === active ? 'true' : undefined}
                className={id === active ? 'font-medium text-foreground' : ''}
                onClick={() => onTab(id)}
              >
                {t(`sheet.tab.${id}`)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}

// ref: e0cd61c79583
