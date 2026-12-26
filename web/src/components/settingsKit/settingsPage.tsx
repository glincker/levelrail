import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  PinGlassIcon,
  SearchGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import {
  matchesQuery,
  PageContext,
  useSettingsPage,
  type SectionEntry,
} from './settingsPageContext'

const PIN_PREFIX = 'levelrail.settings.pins.'

function readPins(key: string): string[] {
  try {
    const raw = window.localStorage.getItem(PIN_PREFIX + key)
    const parsed: unknown = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed)
      ? parsed.filter((v): v is string => typeof v === 'string')
      : []
  } catch {
    return []
  }
}

/** Page scope for SettingsSection: filter, pins (localStorage), reveal requests. */
export function SettingsPage({
  pageKey,
  children,
}: {
  pageKey: string
  children: ReactNode
}) {
  const [sections, setSections] = useState<SectionEntry[]>([])
  const [query, setQuery] = useState('')
  const [pinned, setPinned] = useState<string[]>(() => readPins(pageKey))
  const [revealed, setRevealed] = useState<{ id: string; n: number } | null>(
    null,
  )

  const register = useCallback((entry: SectionEntry) => {
    setSections((prev) => {
      const at = prev.findIndex((s) => s.id === entry.id)
      if (at < 0) return [...prev, entry]
      const next = [...prev]
      next[at] = entry
      return next
    })
    return () => {
      setSections((prev) => prev.filter((s) => s.id !== entry.id))
    }
  }, [])

  const togglePin = useCallback(
    (id: string) => {
      setPinned((prev) => {
        const next = prev.includes(id)
          ? prev.filter((p) => p !== id)
          : [...prev, id]
        try {
          window.localStorage.setItem(
            PIN_PREFIX + pageKey,
            JSON.stringify(next),
          )
        } catch {
          // Storage can be full or blocked; pins then last for this visit.
        }
        return next
      })
    },
    [pageKey],
  )

  const reveal = useCallback((id: string) => {
    setRevealed((prev) => ({ id, n: (prev?.n ?? 0) + 1 }))
  }, [])

  const { t } = useTranslation('settingsKit')
  const labels = useMemo(
    () => ({
      linkCopied: t('page.linkCopied'),
      copyLink: (title: string) => t('page.copyLink', { title }),
      pin: (title: string) => t('page.pin', { title }),
      unpin: (title: string) => t('page.unpin', { title }),
    }),
    [t],
  )
  const value = useMemo(
    () => ({
      labels,
      sections,
      register,
      query,
      setQuery,
      pinned,
      togglePin,
      reveal,
      revealed,
    }),
    [labels, sections, register, query, pinned, togglePin, reveal, revealed],
  )
  return <PageContext.Provider value={value}>{children}</PageContext.Provider>
}

/** One bordered list holding a page's sections, divided evenly. */
export function SettingsSectionList({ children }: { children: ReactNode }) {
  return (
    <div className="rounded-xl border border-border bg-card [&>*:first-child]:border-t-0 [&>*:first-child>section:first-child]:border-t-0">
      {children}
    </div>
  )
}

/** Open section cards in two columns when the content area is wide enough. */
export function SettingsPanelGrid({ children }: { children: ReactNode }) {
  return (
    <div className="@container">
      <div className="grid gap-3 @4xl:grid-cols-2 [&>*]:min-w-0">
        {children}
      </div>
    </div>
  )
}

// Which registered section is in view, for the index highlight.
function useScrollSpy(ids: readonly string[]): string | undefined {
  const [active, setActive] = useState<string>()
  const key = ids.join('|')
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return
    const seen = new Map<string, boolean>()
    const observer = new IntersectionObserver(
      (entries) => {
        for (const e of entries) seen.set(e.target.id, e.isIntersecting)
        setActive(key.split('|').find((id) => seen.get(id)))
      },
      { rootMargin: '-80px 0px -55% 0px' },
    )
    for (const id of key.split('|')) {
      const el = id ? document.getElementById(id) : null
      if (el) observer.observe(el)
    }
    return () => {
      observer.disconnect()
    }
  }, [key])
  return active
}

/** Sticky bar: needs-attention strip, page filter and a slim section index with scroll spy. */
export function SettingsPageIndex({ label }: { label: string }) {
  const { t } = useTranslation('settingsKit')
  const page = useSettingsPage()
  const inputId = useId()
  const ids = useMemo(() => page?.sections.map((s) => s.id) ?? [], [page])
  const active = useScrollSpy(ids)
  if (!page) return null
  const { sections, query, setQuery, pinned, reveal } = page
  const ordered = [
    ...sections.filter((s) => pinned.includes(s.id)),
    ...sections.filter((s) => !pinned.includes(s.id)),
  ]
  const needs = sections.filter((s) => s.attention)
  const matching = sections.filter((s) => matchesQuery(s, query))

  return (
    <div className="space-y-2 lg:sticky lg:top-2 lg:z-10">
      {needs.length > 0 ? (
        <ul
          aria-label={t('page.attention')}
          className="flex flex-wrap items-center gap-2 rounded-xl border border-warning/40 bg-warning/10 px-3 py-2"
        >
          <TriangleAlertGlassIcon
            aria-hidden="true"
            className="size-4 shrink-0 text-warning"
          />
          {needs.map((s) => (
            <li key={s.id} className="flex items-center gap-1.5 text-xs">
              <span className="font-medium text-foreground">{s.title}:</span>
              <span className="text-muted-foreground">
                {s.attention?.label}
              </span>
              <Button
                type="button"
                size="xs"
                variant="outline"
                onClick={() => {
                  if (s.attention?.onFix) s.attention.onFix()
                  else reveal(s.id)
                }}
              >
                {s.attention?.fixLabel ?? t('page.fix')}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <nav
        aria-label={label}
        className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-popover/95 px-2 py-1.5 shadow-floating backdrop-blur"
      >
        <div
          role="search"
          className="relative w-full shrink-0 sm:w-44 sm:border-r sm:border-border sm:pr-2"
        >
          <label htmlFor={inputId} className="sr-only">
            {t('page.filter')}
          </label>
          <SearchGlassIcon
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            id={inputId}
            type="search"
            value={query}
            placeholder={t('page.filter')}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
            className="h-8 border-0 bg-transparent pl-7 text-xs shadow-none focus-visible:ring-1"
          />
        </div>
        <p role="status" className="sr-only">
          {query ? t('search.count', { count: matching.length }) : null}
        </p>
        <ul className="flex min-w-0 flex-wrap items-center gap-1">
          {ordered.map((s) => {
            const dim = !matchesQuery(s, query)
            return (
              <li key={s.id}>
                <a
                  href={`#${s.id}`}
                  aria-current={active === s.id ? 'location' : undefined}
                  onClick={(e) => {
                    e.preventDefault()
                    reveal(s.id)
                  }}
                  className={cn(
                    'inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs whitespace-nowrap text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
                    active === s.id && 'bg-muted font-medium text-foreground',
                    dim && 'opacity-40',
                  )}
                >
                  {pinned.includes(s.id) ? (
                    <PinGlassIcon aria-hidden="true" className="size-3" />
                  ) : null}
                  {s.attention ? (
                    <span
                      aria-hidden="true"
                      className="size-1.5 rounded-full bg-warning"
                    />
                  ) : null}
                  {s.title}
                </a>
              </li>
            )
          })}
        </ul>
      </nav>
    </div>
  )
}

// ref: caa535343cb6
