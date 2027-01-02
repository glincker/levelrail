import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { createScrollSpy, type TocItem } from './pageTocSpy'

export type { TocItem } from './pageTocSpy'

function prefersReducedMotion(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  )
}

function hashId(): string | null {
  const raw = window.location.hash.replace(/^#/, '')
  if (!raw) return null
  try {
    return decodeURIComponent(raw)
  } catch {
    // A hand-typed "%" is not an escape; use the text as it is.
    return raw
  }
}

const SETTLE_MS = 5000
const USER_INPUT = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const

/** Keeps id at the top while content above it loads, until the reader takes over. */
function holdAtTarget(id: string): () => void {
  const el = document.getElementById(id)
  if (!el) return () => {}
  const scroll = () => {
    el.scrollIntoView({ block: 'start' })
  }
  scroll()
  if (typeof ResizeObserver === 'undefined') return () => {}
  const observer = new ResizeObserver(scroll)
  for (let p = el.parentElement; p; p = p.parentElement) observer.observe(p)
  const release = () => {
    observer.disconnect()
    window.clearTimeout(timer)
    for (const e of USER_INPUT) window.removeEventListener(e, release)
  }
  const timer = window.setTimeout(release, SETTLE_MS)
  for (const e of USER_INPUT) window.addEventListener(e, release)
  return release
}

/** Small right rail of dots, one per section; labels open on hover or focus. Hidden under xl. */
export function PageToc({
  items,
  variant = 'dots',
  title,
}: Readonly<{
  items: readonly TocItem[]
  /** `list` is a labelled sticky column for wide screens, `dots` the fixed rail. */
  variant?: 'dots' | 'list'
  title?: string
}>) {
  const { t } = useTranslation('dbOverview')
  const [active, setActive] = useState<string | null>(null)
  const ids = useMemo(() => items.map((i) => i.id), [items])
  const idKey = ids.join('|')

  const scrollTo = useCallback((id: string) => {
    const el = document.getElementById(id)
    if (!el) return
    el.scrollIntoView({
      behavior: prefersReducedMotion() ? 'auto' : 'smooth',
      block: 'start',
    })
  }, [])

  useEffect(() => {
    const present = ids.filter((id) => document.getElementById(id))
    const stop = createScrollSpy(present, setActive)
    // A deep link lands after lazy cards mount, so re-scroll once content settles.
    const target = hashId()
    let raf = 0
    let release = () => {}
    if (target && document.getElementById(target)) {
      raf = window.requestAnimationFrame(() => {
        if (present.includes(target)) setActive(target)
        release = holdAtTarget(target)
      })
    }
    return () => {
      stop()
      window.cancelAnimationFrame(raf)
      release()
    }
    // idKey stands in for ids so a new array with the same sections does not re-observe.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [idKey])

  if (variant === 'list') {
    return (
      <nav
        aria-label={title ?? t('toc.label')}
        className="sticky top-(--glinr-aside-top,5rem) hidden self-start xl:block"
      >
        {title ? (
          <p className="mb-2 px-2 text-sm font-medium text-foreground">
            {title}
          </p>
        ) : null}
        <ul className="flex flex-col border-l border-border">
          {items.map((item) => {
            const on = item.id === active
            return (
              <li key={item.id}>
                <a
                  href={`#${item.id}`}
                  aria-current={on ? 'location' : undefined}
                  onClick={(e) => {
                    e.preventDefault()
                    scrollTo(item.id)
                    window.history.replaceState(null, '', `#${item.id}`)
                    setActive(item.id)
                  }}
                  className={cn(
                    '-ml-px block border-l-2 px-3 py-1.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    on
                      ? 'border-state-accent font-medium text-foreground'
                      : 'border-transparent text-muted-foreground hover:text-foreground',
                  )}
                >
                  {item.label}
                </a>
              </li>
            )
          })}
        </ul>
      </nav>
    )
  }

  return (
    <nav
      aria-label={t('toc.label')}
      className="group/toc fixed top-1/2 right-3 z-30 hidden -translate-y-1/2 xl:block"
    >
      <ul className="flex flex-col rounded-lg border border-transparent p-1 transition-colors duration-150 group-hover/toc:border-border group-hover/toc:bg-card/95 group-hover/toc:shadow-sm group-focus-within/toc:border-border group-focus-within/toc:bg-card/95 group-focus-within/toc:shadow-sm motion-reduce:transition-none">
        {items.map((item) => {
          const on = item.id === active
          return (
            <li key={item.id}>
              <a
                href={`#${item.id}`}
                aria-current={on ? 'location' : undefined}
                onClick={(e) => {
                  e.preventDefault()
                  scrollTo(item.id)
                  window.history.replaceState(null, '', `#${item.id}`)
                  setActive(item.id)
                }}
                className="flex h-6 items-center justify-end gap-2 rounded px-1.5 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span
                  className={cn(
                    'max-w-0 overflow-hidden whitespace-nowrap opacity-0 transition-[max-width,opacity] duration-150 group-hover/toc:max-w-40 group-hover/toc:opacity-100 group-focus-within/toc:max-w-40 group-focus-within/toc:opacity-100 motion-reduce:transition-none',
                    on && 'font-medium text-foreground',
                  )}
                >
                  {item.label}
                </span>
                <span
                  aria-hidden="true"
                  className={cn(
                    'block rounded-full transition-all duration-150 motion-reduce:transition-none',
                    on
                      ? 'h-2 w-2 bg-primary'
                      : 'h-1.5 w-1.5 bg-muted-foreground/40',
                  )}
                />
              </a>
            </li>
          )
        })}
      </ul>
    </nav>
  )
}
