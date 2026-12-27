import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { skipToken, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { asCount } from '@/lib/utils'
import { certsKey, type CertificatesList } from '../../queries/cloudflareCerts'
import { expiryState } from './certs/certModel'
import {
  panelId,
  tabId,
  type CloudflareTab,
  type CloudflareTabGroup,
} from './tabRegistry'
import { GROUP_ICON, GROUP_ORDER, orderInGroup, TAB_META } from './tabGroups'

const groupId = (g: string) => `cf-group-${g}`

// Reads the cached certificates list only; skipToken means this never fetches.
function useExpiringCerts(): number {
  const { data } = useQuery<CertificatesList>({
    queryKey: certsKey,
    queryFn: skipToken,
  })
  // Captured once so the badge does not flicker between renders.
  const [now] = useState(() => Date.now())
  if (!data) return 0
  const bad = (iso: string) => expiryState(iso, undefined, now) !== 'ok'
  let n = 0
  for (const z of data.zones) {
    n += z.edge.filter((c) => bad(c.expires_at)).length
    n += z.origin.filter((c) => bad(c.expires_at)).length
  }
  return n
}

// Arrow, Home and End inside one tablist; `pick` receives the new index.
function rowKeys(
  e: KeyboardEvent<HTMLDivElement>,
  count: number,
  at: number,
  pick: (i: number) => void,
) {
  const last = count - 1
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
  pick(next)
}

function Count({ n, label }: Readonly<{ n: number; label: string }>) {
  if (n <= 0) return null
  return (
    <span
      title={label}
      className="rounded-full bg-tone-warning-soft px-1.5 text-xs text-tone-warning"
    >
      {n}
      <span className="sr-only"> {label}</span>
    </span>
  )
}

const BTN =
  'flex h-8 shrink-0 items-center gap-1.5 rounded-md border border-transparent px-2 text-sm font-medium whitespace-nowrap transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none'
const ON = 'choice-active text-foreground'
const OFF = 'text-muted-foreground hover:bg-accent hover:text-foreground'

// Two levels, no horizontal scroll: group pills, then the active group's tabs.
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
  const root = useRef<HTMLDivElement>(null)
  const last = useRef<Partial<Record<CloudflareTabGroup, string>>>({})
  const counts: Record<string, number> = {
    ...badges,
    certificates: useExpiringCerts(),
  }
  const attention = (n: number) => t('attention', { count: n })

  const groups = GROUP_ORDER.map((g) => ({
    id: g,
    tabs: orderInGroup(tabs.filter((x) => x.group === g)),
  })).filter((g) => g.tabs.length > 0)
  const current = tabs.find((x) => x.id === active)
  const activeGroup = groups.find((g) => g.id === current?.group)
  useEffect(() => {
    if (current) last.current[current.group] = current.id
  }, [current])

  const focusId = (id: string) =>
    root.current?.querySelector<HTMLElement>(`#${CSS.escape(id)}`)?.focus()
  const goGroup = (i: number) => {
    const g = groups[i]
    if (!g) return
    const remembered = g.tabs.find((x) => x.id === last.current[g.id])
    const target = remembered ?? g.tabs[0]
    if (!target) return
    onSelect(target.id)
    focusId(groupId(g.id))
  }
  const goTab = (i: number) => {
    const target = activeGroup?.tabs[i]
    if (!target) return
    onSelect(target.id)
    focusId(tabId(target.id))
  }
  const groupAt = groups.findIndex((g) => g.id === activeGroup?.id)
  const tabAt = activeGroup?.tabs.findIndex((x) => x.id === active) ?? -1

  return (
    <div
      ref={root}
      className="@container/tabs flex min-w-0 flex-col gap-1 py-1"
    >
      <div
        role="tablist"
        aria-label={t('groupsLabel')}
        onKeyDown={(e) => rowKeys(e, groups.length, groupAt, goGroup)}
        className="flex flex-wrap gap-0.5"
      >
        {groups.map((g) => {
          const on = g.id === activeGroup?.id
          const Icon = GROUP_ICON[g.id]
          const n = g.tabs.reduce((sum, x) => sum + asCount(counts[x.id]), 0)
          const label = t(`groups.${g.id}`)
          return (
            <button
              key={g.id}
              id={groupId(g.id)}
              type="button"
              role="tab"
              aria-selected={on}
              aria-controls={on ? panelId(active) : undefined}
              tabIndex={on ? 0 : -1}
              title={label}
              onClick={() => goGroup(groups.indexOf(g))}
              className={`${BTN} ${on ? ON : OFF}`}
            >
              <Icon aria-hidden="true" className="size-4 shrink-0" />
              <span
                className={on ? '' : 'sr-only @min-[32rem]/tabs:not-sr-only'}
              >
                {label}
              </span>
              <Count n={n} label={attention(n)} />
            </button>
          )
        })}
      </div>
      {activeGroup && activeGroup.id !== 'overview' ? (
        <div
          role="tablist"
          aria-label={t(`groups.${activeGroup.id}`)}
          onKeyDown={(e) => rowKeys(e, activeGroup.tabs.length, tabAt, goTab)}
          className="flex flex-wrap gap-0.5"
        >
          {activeGroup.tabs.map((tab) => {
            const on = tab.id === active
            const Icon = TAB_META[tab.id]?.icon ?? LayersGlassIcon
            const label = t(tab.labelKey)
            const n = asCount(counts[tab.id])
            return (
              <button
                key={tab.id}
                id={tabId(tab.id)}
                type="button"
                role="tab"
                aria-selected={on}
                aria-controls={panelId(tab.id)}
                tabIndex={on ? 0 : -1}
                title={label}
                onClick={() => onSelect(tab.id)}
                className={`${BTN} ${on ? ON : OFF}`}
              >
                <Icon aria-hidden="true" className="size-4 shrink-0" />
                <span
                  className={on ? '' : 'sr-only @min-[40rem]/tabs:not-sr-only'}
                >
                  {label}
                </span>
                {tab.beta ? (
                  <span className="rounded-full bg-muted-foreground/15 px-1.5 text-xs text-muted-foreground">
                    {t('beta')}
                  </span>
                ) : null}
                <Count n={n} label={attention(n)} />
              </button>
            )
          })}
        </div>
      ) : null}
    </div>
  )
}

// ref: d0b72e30e12a
