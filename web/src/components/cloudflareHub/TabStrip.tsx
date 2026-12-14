import { useRef, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { panelId, tabId, type CloudflareTab } from './tabRegistry'

// Matte segmented control with roving focus; arrow keys select, like a native tablist.
export function TabStrip({
  tabs,
  active,
  onSelect,
  badges = {},
}: Readonly<{
  tabs: CloudflareTab[]
  active: string
  onSelect: (id: string) => void
  badges?: Record<string, number>
}>) {
  const { t } = useTranslation('cloudflareHub')
  const ref = useRef<HTMLDivElement>(null)
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const at = tabs.findIndex((x) => x.id === active)
    const last = tabs.length - 1
    const next =
      e.key === 'ArrowRight'
        ? Math.min(last, at + 1)
        : e.key === 'ArrowLeft'
          ? Math.max(0, at - 1)
          : e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? last
              : -1
    if (next < 0) return
    e.preventDefault()
    const target = tabs[next]
    if (!target) return
    onSelect(target.id)
    ref.current?.querySelector<HTMLElement>(`#${tabId(target.id)}`)?.focus()
  }
  return (
    <div
      ref={ref}
      role="tablist"
      aria-label={t('tabsLabel')}
      onKeyDown={onKeyDown}
      className="flex w-fit max-w-full gap-0.5 overflow-x-auto rounded-lg bg-muted p-0.5"
    >
      {tabs.map((tab) => {
        const on = tab.id === active
        return (
          <button
            key={tab.id}
            id={tabId(tab.id)}
            type="button"
            role="tab"
            aria-selected={on}
            aria-controls={panelId(tab.id)}
            tabIndex={on ? 0 : -1}
            onClick={() => onSelect(tab.id)}
            className={`h-7 shrink-0 rounded-md border border-transparent px-3 text-sm font-medium whitespace-nowrap transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none ${on ? 'choice-active text-foreground' : 'text-muted-foreground hover:bg-accent hover:text-foreground'}`}
          >
            {t(tab.labelKey)}
            {tab.beta ? (
              <span className="ml-1.5 rounded-full bg-muted-foreground/15 px-1.5 text-xs text-muted-foreground">
                {t('beta')}
              </span>
            ) : null}
            {badges[tab.id] ? (
              <span className="ml-1.5 rounded-full bg-tone-warning-soft px-1.5 text-xs text-tone-warning">
                {badges[tab.id]}
              </span>
            ) : null}
          </button>
        )
      })}
    </div>
  )
}

// ref: d0b72e30e12a
