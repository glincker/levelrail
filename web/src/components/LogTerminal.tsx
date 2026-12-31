import { copyText } from '@/lib/clipboard'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useTranslation } from 'react-i18next'
import {
  ArrowDownGlassIcon,
  MaximizeGlassIcon,
  MinimizeGlassIcon,
  PauseGlassIcon,
} from '@thesvg/ui-react'
import type { LogLine } from '../hooks/useLogStream'
import {
  parseLogQuery,
  filterLogLines,
  nextErrorStep,
  type ErrorStep,
  logFileName,
  logLinesToText,
  type LogFilter,
} from '../lib/logFilter'
import { readLogView, writeLogView } from '../lib/deployViewUrl'
import { useNowTick } from '../hooks/useNowTick'
import { extendAnsiStates, newAnsiStateCache } from '../lib/ansiRender'
import { readLogSelection } from '../lib/logSelection'
import { LogRow, LOG_ROW_HEIGHT_PX as ROW_HEIGHT_PX } from './LogRow'
import { LogStepHeader } from './LogStepHeader'
import { useLogSteps } from '../hooks/useLogSteps'
import { firstFailureLine } from '../lib/logSteps'
import type { LineRange } from '../lib/logPermalink'
import { LogToolbar } from './LogToolbar'
import { LogLevelStrip } from './LogLevelStrip'
import { Dialog, DialogContent, DialogTitle } from './ui/dialog'
import { LOG_EMPTY_MESSAGE } from '../lib/logMessages'

// How close to the bottom (px) still counts as "at the bottom" for
// auto-scroll purposes. scrollHeight/clientHeight are subject to
// sub-pixel rounding, so an exact-zero comparison would flap.
const BOTTOM_THRESHOLD_PX = 32

const WRAP_KEY = 'levelrail.logs.wrap'

// Storage can throw (private mode, blocked site data); wrapping stays the default then.
function readWrap(): boolean {
  try {
    return window.localStorage.getItem(WRAP_KEY) !== 'false'
  } catch {
    return true
  }
}

function writeWrap(value: boolean) {
  try {
    window.localStorage.setItem(WRAP_KEY, String(value))
  } catch {
    // The choice still applies to this view.
  }
}

// The virtualized terminal window both SSE log views (routes/apps/$name/
// logs.tsx's live tab and routes/apps/$name/deploys/$deployId/logs.tsx)
// render, once each already has its own useLogStream(url) connection:
// same virtualizer setup, same scroll-follow/pause logic, same row
// rendering, same resume button, originally two separate, near-identical
// copies of this exact body. Deliberately takes lines/isPaused/pause/
// resume as props rather than a url and calling useLogStream itself: the
// two callers' status rows above this component differ in real, not just
// cosmetic ways (the embedded app-logs panel wants a single line count,
// the deploy-logs route wants a full page header naming the app and
// deploy), and both already need the same useLogStream data to build
// those headers. Owning the hook call here too would mean either a
// second, wasteful EventSource connection to the same endpoint just for
// the header, or this component reaching up into its caller's header via
// a render prop for no real gain. Staying purely presentational (given
// the stream's data, render and scroll-follow it) is the actual
// boundary, not "owns everything log-stream-related."
export function LogTerminal({
  lines: allLines,
  isPaused,
  pause,
  resume,
  heightClassName = 'h-[65vh]',
  emptyStateMessage = LOG_EMPTY_MESSAGE,
  emptyStatePulse = true,
  isFinished = false,
  scrollTarget = null,
  foldSteps = false,
  lineLink,
  linkedRange = null,
  resourceName,
  urlFilter = false,
}: {
  lines: LogLine[]
  isPaused: boolean
  pause: () => void
  resume: () => void
  heightClassName?: string
  emptyStateMessage?: string
  // False for a state that will never resolve into output (e.g. an
  // image-sourced deploy, which has no build step to wait on): the
  // pulsing dot otherwise implies output is still coming.
  emptyStatePulse?: boolean
  // True once the underlying process (e.g. a deploy attempt) has reached
  // a terminal state. Stops force-scrolling on new lines even if the
  // user never manually scrolled away from the bottom, so a user reading
  // historical output isn't yanked to the bottom after the process is
  // already done. Live app/database log streams never finish, so callers
  // for those simply omit this.
  isFinished?: boolean
  // Ask the terminal to scroll a line (by LogLine id) to the top. A new
  // object per request, so asking for the same line twice still scrolls.
  scrollTarget?: { id: number } | null
  /** Group build output into foldable steps and open on the first failure. */
  foldSteps?: boolean
  /** Builds a shareable URL; turns on line numbers. */
  lineLink?: (range: LineRange) => string
  /** Lines to highlight and scroll to, read from the URL on load. */
  linkedRange?: LineRange | null
  /** Names the downloaded file, so logs of two apps can be told apart. */
  resourceName?: string
  /** Keeps the search text and level in the page URL. */
  urlFilter?: boolean
}) {
  const { t } = useTranslation('observability')
  const { t: tc } = useTranslation('common')
  const [isFullscreen, setIsFullscreen] = useState(false)
  // Long JSON lines wrap by default so nothing is clipped.
  const [wrap, setWrap] = useState(readWrap)
  const changeWrap = (value: boolean) => {
    setWrap(value)
    writeWrap(value)
  }
  const [expandedId, setExpandedId] = useState<number | null>(null)
  const [filter, setFilter] = useState<LogFilter>(() =>
    urlFilter ? readLogView() : { text: '', stderrOnly: false, level: 'all' },
  )
  // null before the first press, 'none' when a press found no error.
  const [errorStep, setErrorStep] = useState<ErrorStep | 'none' | null>(null)
  const lines = useMemo(
    () => filterLogLines(allLines, filter),
    [allLines, filter],
  )
  const parentRef = useRef<HTMLDivElement>(null)
  // Colour state is tracked over the whole stream, not the filtered view, so a filter keeps it right.
  const ansiCacheRef = useRef(newAnsiStateCache())
  const ansiStarts = useMemo(
    () => extendAnsiStates(ansiCacheRef.current, allLines),
    [allLines],
  )
  // Tick only when the stream actually carries timestamps.
  const hasTimes = allLines[allLines.length - 1]?.at !== undefined
  const now = useNowTick(hasTimes)
  // The toggle button unmounts and remounts as a fresh DOM node across
  // the fullscreen transition (the Dialog portals `body` elsewhere
  // entirely), so the browser's own "what had focus before the popup
  // opened" tracking loses it: by the time Base UI's focus manager reads
  // it, the old node is already gone and activeElement has fallen back to
  // <body>, and its own focus-restore heuristic has nothing to restore
  // to. This ref plus the effect below own that instead: it always
  // points at whichever button instance is currently mounted, and gets
  // focused explicitly on the fullscreen -> non-fullscreen transition.
  const toggleButtonRef = useRef<HTMLButtonElement>(null)
  const wasFullscreenRef = useRef(false)
  useEffect(() => {
    if (wasFullscreenRef.current && !isFullscreen) {
      toggleButtonRef.current?.focus()
    }
    wasFullscreenRef.current = isFullscreen
  }, [isFullscreen])
  // Distinguishes a scroll event caused by the auto-scroll effect below
  // from one caused by the user dragging the scrollbar/wheel/trackpad,
  // so the scroll handler does not immediately re-pause right after an
  // auto-scroll-to-bottom.
  const isAutoScrollingRef = useRef(false)

  const isFiltering =
    filter.text.trim() !== '' ||
    filter.stderrOnly ||
    (filter.level ?? 'all') !== 'all'
  const { groups, items, toggle, reveal } = useLogSteps({
    enabled: foldSteps,
    allLines,
    shownLines: lines,
    filterKey: isFiltering ? JSON.stringify(filter) : '',
    finished: isFinished,
  })

  // One pending jump at a time; a new object scrolls again.
  const [jump, setJump] = useState<{
    id: number
    align: 'start' | 'center'
  } | null>(null)
  const [range, setRange] = useState(linkedRange)
  const [seenTarget, setSeenTarget] = useState<{ id: number } | null>(null)
  const [autoJumped, setAutoJumped] = useState(false)
  const jumpTo = (id: number, align: 'start' | 'center') => {
    reveal(id)
    setJump({ id, align })
  }
  // Adjusted during render so the step is open before the scroll effect runs.
  if (
    scrollTarget &&
    seenTarget !== scrollTarget &&
    allLines.some((l) => l.id === scrollTarget.id)
  ) {
    setSeenTarget(scrollTarget)
    jumpTo(scrollTarget.id, 'start')
  }
  if (!autoJumped) {
    const linkedId = linkedRange ? linkedRange.start - 1 : null
    const target =
      linkedId === null
        ? firstFailureLine(groups)?.id
        : allLines.find((l) => l.id === linkedId)?.id
    if (target !== undefined) {
      setAutoJumped(true)
      jumpTo(target, 'center')
    }
  }
  const firstId = allLines[0]?.id
  const goneLine =
    linkedRange && firstId !== undefined && linkedRange.start - 1 < firstId
      ? linkedRange.start
      : null

  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => parentRef.current,
    getItemKey: (index) => items[index]?.key ?? index,
    estimateSize: () => ROW_HEIGHT_PX,
    overscan: 20,
  })

  // Auto-scroll to the newest line while live and not paused. Pausing
  // (set when the user scrolls up manually, see handleScroll) stops this
  // effect from moving the viewport, but never stops ingestion: lines
  // keep arriving into the ring buffer via the hook regardless of
  // isPaused. This is the exact behavior every real log tail (kubectl
  // logs -f, Railway, Coolify) gives you, and the one most naive
  // implementations get wrong: scrolling up to read an earlier line
  // must not get yanked back to the bottom by the next line arriving.
  useEffect(() => {
    if (isPaused || isFinished || items.length === 0) {
      return
    }
    isAutoScrollingRef.current = true
    virtualizer.scrollToIndex(items.length - 1, { align: 'end' })
    const clearGuard = window.setTimeout(() => {
      isAutoScrollingRef.current = false
    }, 0)
    return () => {
      window.clearTimeout(clearGuard)
    }
  }, [items.length, isPaused, isFinished, virtualizer])

  // Lines keep arriving while paused; the count at pause time lets the
  // resume pill say how many are waiting.
  const [pausedAtCount, setPausedAtCount] = useState(0)
  const pauseTracked = useCallback(() => {
    setPausedAtCount(lines.length)
    pause()
  }, [lines.length, pause])

  const handleScroll = useCallback(() => {
    if (isAutoScrollingRef.current) {
      return
    }
    const el = parentRef.current
    if (!el) {
      return
    }
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
    const atBottom = distanceFromBottom <= BOTTOM_THRESHOLD_PX
    if (atBottom && isPaused) {
      resume()
    } else if (!atBottom && !isPaused) {
      pauseTracked()
    }
  }, [isPaused, pauseTracked, resume])

  // Jump requests pause follow mode first so the next live line does not
  // pull the view back to the bottom.
  const handledJumpRef = useRef<{ id: number } | null>(null)
  useEffect(() => {
    if (!jump || handledJumpRef.current === jump) {
      return
    }
    const idx = items.findIndex(
      (i) => i.kind === 'line' && i.line.id === jump.id,
    )
    if (idx < 0) {
      return
    }
    handledJumpRef.current = jump
    if (!isPaused && !isFinished) {
      pauseTracked()
    }
    if (linkedRange) {
      parentRef.current?.scrollIntoView?.({ block: 'nearest' })
    }
    virtualizer.scrollToIndex(idx, { align: jump.align })
  }, [
    jump,
    items,
    isPaused,
    isFinished,
    linkedRange,
    pauseTracked,
    virtualizer,
  ])

  const handleResumeClick = useCallback(() => {
    resume()
    if (items.length > 0) {
      virtualizer.scrollToIndex(items.length - 1, { align: 'end' })
    }
  }, [resume, items.length, virtualizer])

  const virtualItems = virtualizer.getVirtualItems()

  const handleJumpToError = () => {
    const target = nextErrorStep(
      lines,
      errorStep && errorStep !== 'none' ? errorStep.id : null,
    )
    setErrorStep(target ?? 'none')
    if (!target) {
      return
    }
    pauseTracked()
    jumpTo(target.id, 'center')
  }

  const handleLineNumber = (line: number, extend: boolean) => {
    if (!lineLink) {
      return
    }
    const next =
      extend && range
        ? {
            start: Math.min(range.start, line),
            end: Math.max(range.start, line),
          }
        : { start: line, end: line }
    setRange(next)
    void copyText(lineLink(next), undefined, {
      title: tc('logs.step.linkCopied'),
    })
  }

  const handleCopyAll = useCallback(
    () => copyText(logLinesToText(lines)),
    [lines],
  )
  const handleCopySelection = useCallback(
    () =>
      copyText(readLogSelection(parentRef.current) || logLinesToText(lines)),
    [lines],
  )
  const handleDownload = useCallback(() => {
    const url = URL.createObjectURL(
      new Blob([logLinesToText(lines)], { type: 'text/plain' }),
    )
    const a = document.createElement('a')
    a.href = url
    a.download = logFileName(new Date(), resourceName)
    a.click()
    URL.revokeObjectURL(url)
  }, [lines, resourceName])

  const body = (
    <div
      className={
        isFullscreen
          ? 'relative flex min-h-0 flex-1 flex-col gap-2'
          : 'relative flex flex-1 flex-col gap-2'
      }
    >
      <LogToolbar
        filter={filter}
        onFilterChange={(next) => {
          setFilter(next)
          if (urlFilter) writeLogView(next)
          setErrorStep(null)
        }}
        shown={lines.length}
        total={allLines.length}
        onCopySelection={handleCopySelection}
        onCopyAll={handleCopyAll}
        onDownload={handleDownload}
        onJumpToError={handleJumpToError}
        errorStep={errorStep}
        wrap={wrap}
        onWrapChange={changeWrap}
      />
      <LogLevelStrip
        lines={lines}
        onJump={(id) => {
          pauseTracked()
          jumpTo(id, 'center')
        }}
      />
      {goneLine !== null ? (
        <p role="status" className="text-xs text-muted-foreground">
          {tc('logs.step.lineGone', { line: goneLine })}
        </p>
      ) : null}
      {/* The corner buttons anchor to the log box, so a wrapped toolbar never sits under them. */}
      <div className={isFullscreen ? 'relative min-h-0 flex-1' : 'relative'}>
        <div
          ref={parentRef}
          onScroll={handleScroll}
          role="region"
          aria-label={t('logs.output')}
          tabIndex={0}
          className={`glinr-terminal ${isFullscreen ? 'h-full' : heightClassName} scrollbar-stable overflow-auto rounded-lg border border-glinr-code-border bg-glinr-code-bg font-mono text-xs leading-5 text-glinr-code-fg selection:bg-glinr-code-selection focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none`}
        >
          {lines.length === 0 ? (
            <p className="flex items-center gap-2 px-3 py-2 text-glinr-code-muted">
              <span
                aria-hidden="true"
                className={`size-1.5 rounded-full bg-glinr-code-muted ${emptyStatePulse ? 'animate-pulse motion-reduce:animate-none' : ''}`}
              />
              {emptyStateMessage}
            </p>
          ) : (
            <div
              style={{
                height: virtualizer.getTotalSize(),
                position: 'relative',
              }}
            >
              {virtualItems.map((virtualRow) => {
                const item = items[virtualRow.index]
                if (!item) {
                  return null
                }
                if (item.kind === 'step') {
                  return (
                    <LogStepHeader
                      key={virtualRow.key}
                      group={item.group}
                      open={item.open}
                      hits={item.hits}
                      index={virtualRow.index}
                      start={virtualRow.start}
                      measure={virtualizer.measureElement}
                      onToggle={() => {
                        // Folding while following would be undone by the next line.
                        if (!isPaused && !isFinished) pauseTracked()
                        toggle(item.key, item.open)
                      }}
                    />
                  )
                }
                const logLine = item.line
                const number = logLine.id + 1
                return (
                  <LogRow
                    key={virtualRow.key}
                    logLine={logLine}
                    index={virtualRow.index}
                    start={virtualRow.start}
                    expanded={expandedId === logLine.id}
                    onToggle={() => {
                      setExpandedId((prev) =>
                        prev === logLine.id ? null : logLine.id,
                      )
                    }}
                    measure={virtualizer.measureElement}
                    highlight={parseLogQuery(filter.text).needle}
                    wrap={wrap}
                    now={now}
                    ansiStart={ansiStarts.get(logLine.id)}
                    onLineNumber={lineLink ? handleLineNumber : undefined}
                    selected={
                      range !== null &&
                      number >= range.start &&
                      number <= range.end
                    }
                  />
                )
              })}
            </div>
          )}
        </div>

        <button
          ref={toggleButtonRef}
          type="button"
          onClick={() => {
            setIsFullscreen((prev) => !prev)
          }}
          aria-label={
            isFullscreen ? t('logs.exitFullscreen') : t('logs.viewFullscreen')
          }
          className="glinr-terminal absolute top-2 right-2 rounded p-2 text-glinr-code-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none hover:bg-glinr-code-line-highlight hover:text-glinr-code-fg"
        >
          {isFullscreen ? (
            <MinimizeGlassIcon className="size-5" aria-hidden="true" />
          ) : (
            <MaximizeGlassIcon className="size-5" aria-hidden="true" />
          )}
        </button>

        {!isPaused && !isFinished && lines.length > 0 && (
          <button
            type="button"
            onClick={pauseTracked}
            aria-label={t('live.pause')}
            className="glinr-terminal absolute top-2 right-10 rounded p-2 text-glinr-code-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none hover:bg-glinr-code-line-highlight hover:text-glinr-code-fg"
          >
            <PauseGlassIcon className="size-5" aria-hidden="true" />
          </button>
        )}

        {isPaused && (
          <button
            type="button"
            onClick={handleResumeClick}
            className="glinr-terminal absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border border-glinr-code-border bg-glinr-code-bg px-3 py-1.5 text-xs font-medium text-glinr-code-fg shadow-lg focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none hover:bg-glinr-code-line-highlight"
          >
            <ArrowDownGlassIcon className="size-5" aria-hidden="true" />
            {t('live.resume', {
              count: Math.max(0, lines.length - pausedAtCount),
            })}
          </button>
        )}
      </div>
    </div>
  )

  if (!isFullscreen) {
    return body
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) {
          setIsFullscreen(false)
        }
      }}
    >
      <DialogContent
        size="fullscreen"
        showCloseButton={false}
        className="flex flex-col"
      >
        <DialogTitle className="sr-only">{t('logs.output')}</DialogTitle>
        {body}
      </DialogContent>
    </Dialog>
  )
}
