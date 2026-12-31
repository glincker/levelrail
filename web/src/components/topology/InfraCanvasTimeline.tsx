import { LoadError } from '@/components/LoadError'
import {
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from 'react'
import { createPortal } from 'react-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/formatDate'
import { ApiError, readErrorMessage } from '@/lib/apiError'
import type { TimelinePage } from '../../lib/deployTimeline'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import { HudSlot } from '../canvasShell/HudSlot'
import { useCanvasHud } from '../canvasShell/hudContext'
import {
  landedCount,
  mapEvents,
  marksByApp,
  stepForKey,
  timeAt,
  type MapEvent,
  type MapMark,
} from './mapTimeline'
import '../../styles/mapTimelineMarks.css'

const HOURS = Number(import.meta.env.VITE_MAP_TIMELINE_HOURS ?? 24)
const STEP_MINUTES = Number(
  import.meta.env.VITE_MAP_TIMELINE_STEP_MINUTES ?? 15,
)
const MAX_PAGES = Number(import.meta.env.VITE_MAP_TIMELINE_MAX_PAGES ?? 5)
const PAGE_LIMIT = 200
const RECENT = 3
const STEP_MS = STEP_MINUTES * 60_000
const STEPS = Math.round((HOURS * 3_600_000) / STEP_MS)
const PAGE_STEPS = Math.max(1, Math.round(60 / STEP_MINUTES))

async function fetchWindow(projectId: string, until: number) {
  const since = until - HOURS * 3_600_000
  const pages: TimelinePage[] = []
  let cursor = ''
  do {
    const params = new URLSearchParams({
      project: projectId,
      since: new Date(since).toISOString(),
      until: new Date(until).toISOString(),
      limit: String(PAGE_LIMIT),
    })
    if (cursor) params.set('cursor', cursor)
    const res = await fetch(`/api/v1/deployments/timeline?${params.toString()}`)
    if (!res.ok) {
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `map timeline failed: ${res.status}`),
      )
    }
    const page = (await res.json()) as TimelinePage
    pages.push(page)
    cursor = page.next_cursor
  } while (cursor && pages.length < MAX_PAGES)
  return { events: mapEvents(pages, since, until), partial: cursor !== '' }
}

// Writes marks straight to the cards, and again when panning mounts new ones.
function useCardMarks(
  rootRef: RefObject<HTMLElement | null>,
  nodes: readonly ProjectTopologyNode[],
  marks: ReadonlyMap<string, MapMark>,
) {
  useEffect(() => {
    const root = rootRef.current
    if (!root || marks.size === 0) return
    const byId = new Map<string, MapMark>()
    for (const n of nodes) {
      const mark = n.kind === 'app' ? marks.get(n.label) : undefined
      if (mark) byId.set(n.id, mark)
    }
    const paint = () => {
      for (const el of root.querySelectorAll('[data-node-id]')) {
        const mark = byId.get(el.getAttribute('data-node-id') ?? '')
        if (mark) el.setAttribute('data-map-mark', mark)
      }
    }
    paint()
    const observer = new MutationObserver(paint)
    observer.observe(root, { childList: true, subtree: true })
    return () => {
      observer.disconnect()
      for (const el of root.querySelectorAll('[data-map-mark]')) {
        el.removeAttribute('data-map-mark')
      }
    }
  }, [rootRef, nodes, marks])
}

function Panel({
  projectId,
  nodes,
  rootRef,
  onClose,
}: {
  projectId: string
  nodes: readonly ProjectTopologyNode[]
  rootRef: RefObject<HTMLElement | null>
  onClose: () => void
}) {
  const { t } = useTranslation('mapTimeline')
  const [until, setUntil] = useState(() => Date.now())
  // Only the landed count is state, so dragging between events commits nothing.
  const [landed, setLanded] = useState<number | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const readout = useRef<HTMLSpanElement>(null)
  const query = useQuery({
    queryKey: ['map-timeline', projectId, until] as const,
    queryFn: () => fetchWindow(projectId, until),
    placeholderData: keepPreviousData,
  })
  const events = query.data?.events
  const shown = useMemo<MapEvent[]>(
    () => (landed === null ? [] : (events ?? []).slice(0, landed)),
    [events, landed],
  )
  const marks = useMemo(() => marksByApp(shown), [shown])
  useCardMarks(rootRef, nodes, marks)

  const write = (step: number) => {
    const at = timeAt(step, STEPS, until, STEP_MS)
    const text = step >= STEPS ? t('now') : formatDateTime(new Date(at))
    if (readout.current) readout.current.textContent = text
    input.current?.setAttribute('aria-valuetext', text)
    return at
  }
  const move = (step: number) => {
    if (input.current) input.current.value = String(step)
    const at = write(step)
    setLanded(step >= STEPS ? null : landedCount(events ?? [], at))
  }
  const goLive = () => {
    move(STEPS)
    setUntil(Date.now())
  }
  useLayoutEffect(() => {
    input.current?.focus()
  }, [])
  useLayoutEffect(() => {
    write(Number(input.current?.value ?? STEPS))
  })

  const failures = shown.filter((e) => e.failed).length
  const recent = shown.slice(-RECENT).reverse()

  return (
    <section
      aria-label={t('title')}
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return
        e.stopPropagation()
        onClose()
      }}
      onPointerDown={(e) => e.stopPropagation()}
      className="flex w-full max-w-xl flex-col gap-2 rounded-xl border border-border bg-card/95 p-3 text-sm text-card-foreground shadow-md motion-safe:animate-in motion-safe:fade-in motion-safe:duration-150"
    >
      <div className="flex items-center gap-2">
        <span ref={readout} className="font-medium tabular-nums" />
        <Button
          variant={landed === null ? 'secondary' : 'outline'}
          size="xs"
          className="ml-auto"
          aria-pressed={landed === null}
          onClick={goLive}
        >
          {t('live')}
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('close')}
          onClick={onClose}
        >
          <XGlassIcon className="size-4" aria-hidden="true" />
        </Button>
      </div>
      <input
        ref={input}
        type="range"
        min={0}
        max={STEPS}
        step={1}
        defaultValue={STEPS}
        aria-label={t('slider', { hours: HOURS })}
        // Not disabled while loading, so it can take focus on open.
        aria-busy={query.isPending}
        onChange={(e) => move(Number(e.target.value))}
        onKeyDown={(e) => {
          const next = stepForKey(
            e.key,
            Number(e.currentTarget.value),
            STEPS,
            PAGE_STEPS,
          )
          if (next === null) return
          e.preventDefault()
          e.stopPropagation()
          move(next)
        }}
        className="w-full accent-primary"
      />
      {query.isError ? (
        <LoadError
          title={t('error')}
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      ) : query.isPending ? (
        <p className="text-muted-foreground">{t('loading')}</p>
      ) : (
        <p role="status" className="text-xs text-muted-foreground">
          {landed === null
            ? t('inWindow', { count: events?.length ?? 0 })
            : `${t('deploys', { count: shown.length - failures })}, ${t('failures', { count: failures })}`}
          {query.data.partial ? ` ${t('partial')}` : null}
        </p>
      )}
      {recent.length > 0 ? (
        <ul className="flex flex-col gap-0.5 text-xs">
          {recent.map((e) => (
            <li key={`${e.kind}-${e.id}`} className="flex flex-wrap gap-x-2">
              <span className={e.failed ? 'text-destructive' : ''}>
                {t(
                  e.kind === 'alert'
                    ? 'event.alert'
                    : e.failed
                      ? 'event.failed'
                      : 'event.deploy',
                  { app: e.app, detail: e.detail },
                )}
              </span>
              <span className="text-muted-foreground tabular-nums">
                {formatDateTime(new Date(e.at))}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

export default function InfraCanvasTimeline({
  projectId,
  nodes,
  rootRef,
}: {
  projectId: string
  nodes: readonly ProjectTopologyNode[]
  rootRef: RefObject<HTMLElement | null>
}) {
  const { t } = useTranslation('mapTimeline')
  const hud = useCanvasHud()
  const trigger = useRef<HTMLButtonElement>(null)
  // The canvas wrapper, captured on open; null while closed.
  const [host, setHost] = useState<HTMLElement | null>(null)
  const close = () => {
    setHost(null)
    trigger.current?.focus()
  }
  const panel = host ? (
    <Panel
      projectId={projectId}
      nodes={nodes}
      rootRef={rootRef}
      onClose={close}
    />
  ) : null

  return (
    <>
      <Button
        ref={trigger}
        variant={host ? 'secondary' : 'ghost'}
        size="icon-sm"
        className="max-sm:size-11"
        aria-expanded={host !== null}
        aria-label={t('open')}
        title={t('open')}
        onClick={() =>
          setHost(host ? null : (rootRef.current?.parentElement ?? null))
        }
      >
        <ClockGlassIcon className="size-4" aria-hidden="true" />
      </Button>
      {panel && hud ? <HudSlot name="bottom-left">{panel}</HudSlot> : null}
      {panel && host && !hud
        ? createPortal(
            <div className="pointer-events-none absolute inset-x-3 bottom-16 z-20 flex justify-center *:pointer-events-auto max-sm:static max-sm:shrink-0">
              {panel}
            </div>,
            host,
          )
        : null}
    </>
  )
}

// ref: 974fbad7be11
