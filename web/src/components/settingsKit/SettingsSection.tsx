import {
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from 'react'
import { useRouter } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  ChevronDownGlassIcon,
  LinkGlassIcon,
  PinGlassIcon,
} from '@thesvg/ui-react'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import {
  matchesQuery,
  useSettingsPage,
  type SectionAttention,
} from './settingsPageContext'
import { holdInView } from './holdInView'
import { InfoTip } from '../kit/InfoTip'
import { Button } from '@/components/ui/button'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { cn } from '@/lib/utils'
import '@/styles/sectionBody.css'

const FLASH_MS = 2000

export interface SettingsSectionProps {
  id?: string
  icon: ReactNode
  title: string
  description?: string
  /** Longer help, behind an info popover beside the title. */
  info?: ReactNode
  /** Live state for the whole group, such as a StatusPill. */
  status?: ReactNode
  actions?: ReactNode
  /** Keeps actions in the header while collapsed, for a section's main create button. */
  persistentActions?: boolean
  /** One-line state shown while collapsed; giving it makes the section collapsible. */
  summary?: ReactNode
  /** Opens the section by default and lists it in the needs-attention strip. */
  attention?: SectionAttention
  /** True when a value differs from the default, so the section starts open. */
  modified?: boolean
  /** Extra words for the page filter and palette. */
  keywords?: string
  className?: string
  children?: ReactNode
}

// Component tests may mock the router module without useRouter, so a missing
// export counts as no router.
function useOptionalRouter() {
  try {
    return useRouter({ warn: false }) as ReturnType<typeof useRouter> | null
  } catch {
    return null
  }
}

// Works with or without a router: hash links, router navigation and tests.
function useLocationHash(): string {
  const router = useOptionalRouter()
  return useSyncExternalStore(
    (cb) => {
      window.addEventListener('hashchange', cb)
      // Partial router mocks in tests have no subscribe.
      const off =
        typeof router?.subscribe === 'function'
          ? router.subscribe('onResolved', cb)
          : undefined
      return () => {
        window.removeEventListener('hashchange', cb)
        off?.()
      }
    },
    () => window.location.hash.replace(/^#/, ''),
    () => '',
  )
}

let stopHold: () => void = () => undefined

function flash(el: Element | null) {
  if (!el) return
  stopHold()
  stopHold = holdInView(el)
  el.classList.add(
    'ring-2',
    'ring-ring',
    'ring-offset-2',
    'ring-offset-background',
  )
  window.setTimeout(() => {
    el.classList.remove(
      'ring-2',
      'ring-ring',
      'ring-offset-2',
      'ring-offset-background',
    )
  }, FLASH_MS)
}

/** A titled group of SettingRow items; collapses to a one-line summary, deep linkable, pinnable. */
export function SettingsSection({
  id,
  icon,
  title,
  description,
  info,
  status,
  actions,
  persistentActions = false,
  summary,
  attention,
  modified = false,
  keywords = '',
  className,
  children,
}: SettingsSectionProps) {
  const headingId = useId()
  const bodyId = useId()
  const ref = useRef<HTMLElement>(null)
  const page = useSettingsPage()
  const hash = useLocationHash()
  const { copied, copy } = useCopyToClipboard()
  // A section with no body has nothing to open, so its actions stay visible.
  const collapsible =
    summary !== undefined && page !== null && Boolean(children)
  const pinned = id ? (page?.pinned.includes(id) ?? false) : false
  const [userOpen, setUserOpen] = useState<boolean>()
  const query = page?.query ?? ''
  const matched = matchesQuery({ id: id ?? '', title, keywords }, query)
  const open =
    !collapsible ||
    (query.trim() !== '' && matched) ||
    (userOpen ?? (Boolean(attention) || modified || pinned))

  const register = page?.register
  const attentionLabel = attention?.label
  useEffect(() => {
    if (!register || !id) return
    return register({ id, title, keywords, attention })
    // attention is compared by its label so a new object each render does not loop.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [register, id, title, keywords, attentionLabel])

  // Arrival on #section or #row-inside: open, then scroll and highlight.
  useEffect(() => {
    if (!hash || !ref.current) return
    let cancelled = false
    let raf = 0
    let watch: MutationObserver | null = null
    const arrive = (target: HTMLElement): boolean => {
      // An anchor wrapper around the section counts for its first section only.
      const own = ref.current?.contains(target) ?? false
      if (!own && target.querySelector('section') !== ref.current) return false
      const el = own ? target : ref.current
      raf = requestAnimationFrame(() => {
        if (cancelled) return
        setUserOpen(true)
        flash(el)
      })
      return true
    }
    const target = document.getElementById(hash)
    if (target) {
      arrive(target)
    } else {
      // Lazy content may render the target after this effect first runs.
      watch = new MutationObserver(() => {
        const late = document.getElementById(hash)
        if (late && arrive(late)) watch?.disconnect()
      })
      watch.observe(document.body, { childList: true, subtree: true })
      window.setTimeout(() => watch?.disconnect(), 3000)
    }
    return () => {
      cancelled = true
      watch?.disconnect()
      cancelAnimationFrame(raf)
    }
  }, [hash])

  const revealed = page?.revealed
  useEffect(() => {
    if (!revealed || revealed.id !== id) return
    const raf = requestAnimationFrame(() => {
      setUserOpen(true)
      flash(ref.current)
    })
    return () => {
      cancelAnimationFrame(raf)
    }
  }, [revealed, id])

  if (query.trim() !== '' && !matched) return null

  const list = Boolean(page)
  const copyLink =
    id && page ? (
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        className="opacity-0 group-hover/section:opacity-100 focus-visible:opacity-100"
        aria-label={
          copied ? page.labels.linkCopied : page.labels.copyLink(title)
        }
        onClick={(e) => {
          e.stopPropagation()
          copy(`${window.location.origin}${window.location.pathname}#${id}`)
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-4" />
        ) : (
          <LinkGlassIcon className="size-4" />
        )}
      </Button>
    ) : null
  const pin =
    id && page ? (
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-pressed={pinned}
        aria-label={pinned ? page.labels.unpin(title) : page.labels.pin(title)}
        className={cn(
          !pinned &&
            'opacity-0 group-hover/section:opacity-100 focus-visible:opacity-100',
        )}
        onClick={(e) => {
          e.stopPropagation()
          page.togglePin(id)
        }}
      >
        <PinGlassIcon className={cn('size-4', pinned && 'text-primary')} />
      </Button>
    ) : null
  const titleNode = collapsible ? (
    <button
      type="button"
      aria-expanded={open}
      aria-controls={bodyId}
      onClick={(e) => {
        e.stopPropagation()
        setUserOpen(!open)
      }}
      className="rounded-md text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
    >
      {title}
    </button>
  ) : (
    title
  )
  // The state line replaces the pill when collapsed, so it is never said twice.
  const line = !open && summary ? summary : description

  return (
    <section
      ref={ref}
      id={id}
      aria-labelledby={headingId}
      className={cn(
        'group/section scroll-mt-28 transition-shadow motion-reduce:transition-none',
        list ? 'border-t border-border' : 'glinr-surface',
        className,
      )}
    >
      {/* Whole row toggles by pointer; the title button is the keyboard control. */}
      <header
        onClick={
          collapsible
            ? () => {
                setUserOpen(!open)
              }
            : undefined
        }
        className={cn(
          'flex items-center gap-3',
          list ? 'min-h-14 px-4 py-2.5' : 'px-4 pt-(--glinr-card-pad) pb-3',
          collapsible && 'cursor-pointer',
        )}
      >
        <span
          aria-hidden="true"
          className="relative inline-flex size-7 shrink-0 items-center justify-center text-foreground/80 [&_svg]:size-6"
        >
          {icon}
          {attention ? (
            <span className="absolute -top-0.5 -right-0.5 size-2 rounded-full bg-warning" />
          ) : null}
        </span>
        <div className="flex min-w-24 flex-1 flex-col sm:min-w-0 sm:flex-row sm:items-baseline sm:gap-3">
          <div className="flex shrink-0 items-center gap-1.5">
            <h2 id={headingId} className="glinr-panel-header">
              {titleNode}
            </h2>
            {info ? <InfoTip compact>{info}</InfoTip> : null}
          </div>
          {line ? (
            <div className="min-w-0 truncate text-sm text-muted-foreground">
              {typeof line === 'string' ? <ClipReveal text={line} /> : null}
              {line}
            </div>
          ) : null}
        </div>
        <div
          className="flex min-w-0 shrink flex-wrap items-center justify-end gap-1 sm:shrink-0 sm:flex-nowrap"
          onClick={(e) => {
            e.stopPropagation()
          }}
        >
          {open ? status : null}
          {open || persistentActions ? actions : null}
          {copyLink}
          {pin}
        </div>
        {collapsible ? (
          <ChevronDownGlassIcon
            aria-hidden="true"
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none',
              !open && '-rotate-90',
            )}
          />
        ) : null}
      </header>
      {children ? (
        <div
          id={bodyId}
          hidden={!open}
          className="glinr-section-body divide-y divide-border border-t border-border"
        >
          {children}
        </div>
      ) : null}
    </section>
  )
}

// ref: 5048596af58f
