import { useEffect, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent, RefObject } from 'react'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { cn } from '@/lib/utils'

interface FindNode {
  id: string
  label: string
  kind: string
}

function findMatches(nodes: readonly FindNode[], query: string) {
  const q = query.trim().toLowerCase()
  if (!q) return []
  return nodes
    .filter(
      (n) =>
        n.label.toLowerCase().includes(q) || n.kind.toLowerCase().includes(q),
    )
    .map((n) => n.id)
}

// Marks cards through data attributes so the memoized cards never re-render per keystroke.
function markCards(root: HTMLElement | null, matches: string[], on: boolean) {
  if (!root) return
  const hit = new Set(matches)
  root.querySelectorAll<HTMLElement>('[data-node-id]').forEach((el) => {
    const id = el.getAttribute('data-node-id') ?? ''
    if (!on) el.removeAttribute('data-find')
    else el.setAttribute('data-find', hit.has(id) ? 'match' : 'dim')
  })
}

export function InfraCanvasFind({
  nodes,
  rootRef,
  onFly,
  onClose,
  docked = false,
  leftRail = false,
}: {
  nodes: readonly FindNode[]
  rootRef: RefObject<HTMLElement | null>
  onFly: (id: string) => void
  onClose: () => void
  // Same anchor as the map toolbar: clear of the fixed left nav rail.
  // Placed by the canvas overlay rather than by itself.
  docked?: boolean
  leftRail?: boolean
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const returnTo = useRef<Element | null>(null)
  const matches = useMemo(() => findMatches(nodes, query), [nodes, query])
  const current = matches.length ? Math.min(index, matches.length - 1) : -1

  useEffect(() => {
    returnTo.current = document.activeElement
    inputRef.current?.focus()
    const root = rootRef.current
    return () => {
      markCards(root, [], false)
      if (returnTo.current instanceof HTMLElement) returnTo.current.focus()
    }
  }, [rootRef])

  useEffect(() => {
    const root = rootRef.current
    markCards(root, matches, query.trim() !== '')
    // Cards mount as the camera moves, so keep marking the ones that appear.
    if (!root || !query.trim()) return
    const mo = new MutationObserver(() => markCards(root, matches, true))
    mo.observe(root, { childList: true, subtree: true })
    return () => mo.disconnect()
  }, [matches, query, rootRef])

  const go = (step: number) => {
    if (!matches.length) return
    setIndex((current + step + matches.length) % matches.length)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    e.stopPropagation()
    if (e.key === 'Escape') {
      e.preventDefault()
      onClose()
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      go(1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      go(-1)
    } else if (e.key === 'Enter' && current >= 0) {
      e.preventDefault()
      const id = matches[current] ?? ''
      onFly(id)
      // Hand focus to the card, so Escape no longer returns to the field.
      returnTo.current = null
      onClose()
      requestAnimationFrame(() =>
        rootRef.current
          ?.querySelector<HTMLElement>(`[data-node-id="${CSS.escape(id)}"]`)
          ?.focus(),
      )
    }
  }

  const count = query.trim()
    ? matches.length
      ? t('find.count', { current: current + 1, total: matches.length })
      : t('find.none')
    : ''

  return (
    <div
      role="search"
      onPointerDown={(e) => e.stopPropagation()}
      className={cn(
        'flex items-center gap-2 rounded-lg border border-border bg-card px-2 py-1 shadow-md sm:w-72',
        !docked &&
          'absolute bottom-14 left-3 right-3 z-20 sm:right-auto max-sm:static max-sm:mx-3 max-sm:mt-2',
        !docked && leftRail && 'md:left-20',
      )}
    >
      <SearchGlassIcon className="size-4 shrink-0 text-muted-foreground" />
      <input
        ref={inputRef}
        type="text"
        value={query}
        onChange={(e) => {
          setQuery(e.target.value)
          setIndex(0)
        }}
        onKeyDown={onKeyDown}
        aria-label={t('find.label')}
        placeholder={t('find.placeholder')}
        className="min-w-0 flex-1 bg-transparent py-1 text-sm outline-none placeholder:text-muted-foreground"
      />
      <span
        aria-hidden="true"
        className="shrink-0 text-xs text-muted-foreground"
      >
        {count}
      </span>
      <span role="status" aria-live="polite" className="sr-only">
        {count}
      </span>
    </div>
  )
}

// ref: 8d8e4be02be7
