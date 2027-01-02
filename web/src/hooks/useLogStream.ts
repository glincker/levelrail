import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react'
import type { AppRunStatus } from '../types/containerExit'
import { parseLogTime } from '../lib/logTime'
import { setVisibleInterval } from '../lib/pageVisibility'

// Generic SSE log-tailing hook, shared by two real backends behind the
// same wire contract: GET /api/v1/apps/{name}/deploys/{deployId}/logs
// (one build/deploy attempt's output, internal/api/deploy_attempts.go)
// and GET /api/v1/apps/{name}/logs/stream (a running app container's
// live output, internal/api/live_logs.go). Originally written and named
// for the deploy-log case only (useDeployLogStream/DeployLogLine); when
// the live app-log endpoint landed with the identical contract, this
// hook was generalized in place rather than duplicated, since nothing
// about its connection handling, ring buffer, or pause/resume logic was
// ever actually deploy-specific, only its name and doc comments were.
// Both backends hold the connection open indefinitely rather than
// closing it once they run out of data to send right now (see either
// handler's own doc comment for why), so this hook's lack of manual
// reconnect logic is safe for both: EventSource only ever needs to
// reconnect on a genuine network drop, not as part of normal operation.
//
//   Content-Type: text/event-stream
//
// Each event's `data:` payload is EITHER:
//   - a bare string: the raw log line, no framing, OR
//   - a JSON object: { "line": string, "stream": "stdout" | "stderr" | "system" }
//     ("system" is the live app-log stream's own container-cutover
//     marker, see LogLine.stream's own doc comment.)
//
// Both real backends send the JSON shape (sseLogEvent in
// internal/api/deploy_attempts.go), since distinguishing stdout/stderr is
// useful for highlighting failed build steps or a crashing app alike.
// `parseEventPayload` below tries JSON.parse first and falls back to
// treating the whole payload as a bare line, so this hook does not
// hard-fail against either shape. Log lines arrive as the default
// `message` event; the live app-log stream also sends a named `status`
// event (running, or how the container exited), exposed as runStatus.
//
// EventSource reconnects on its own after a dropped connection (this
// clean reconnection behavior, plus being simpler through proxies, is
// exactly why SSE was chosen over WebSockets), so this hook does not
// implement any retry/backoff logic itself.
//
// Neither backend supports SSE's own Last-Event-ID resume (no `id:`
// field is ever sent, see either handler's own doc comment on its
// backfill/replay burst), so a same-URL reconnect after a genuine
// network drop re-runs that same burst from scratch: up to the last 200
// lines for a live app/database log, or the whole persisted log for a
// deploy log. Left uncorrected, every such reconnect would visibly
// duplicate onto whatever this hook already rendered, since onmessage
// only ever appends. See createReplayFilter below for the client-side fix.

export interface LogLine {
  /** Monotonic id local to this hook instance, stable virtualization key. */
  id: number
  line: string
  // 'system' is a control-plane-synthesized marker, not real container
  // output (internal/api/live_logs.go's previousContainerTransitionLine):
  // a live app log stream cutting from one container to another mid-session
  // after a deploy. Only the live app-log backend ever sends it; the
  // deploy-log backend never does.
  stream: 'stdout' | 'stderr' | 'system'
  /** Epoch ms from the server's `at`, when the stream provides one. */
  at?: number
}

export type LogStreamConnectionState = 'connecting' | 'open' | 'error'

export interface UseLogStreamResult {
  /** Bounded window of the most recent lines, oldest first. */
  lines: LogLine[]
  connectionState: LogStreamConnectionState
  /** True once the caller has paused (see pause()); ingestion never stops. */
  isPaused: boolean
  /** Marks the stream paused. Purely a flag for the caller (e.g. to stop
   *  auto-scrolling); this hook keeps appending lines regardless. */
  pause: () => void
  resume: () => void
  /** Latest `event: status` from the live app-log stream: null until one
   *  arrives, and always null for the deploy-log stream, which sends none. */
  runStatus: AppRunStatus | null
  /** How lines are arriving: SSE, the polling fallback, or intentionally closed. */
  transport: LogStreamTransport
  /** Epoch ms of the last open or message event, null before the first. */
  lastEventAt: number | null
  /** Epoch ms of the next scheduled reconnect attempt, null when none. */
  retryAt: number | null
  /** Reconnect now (or leave the polling fallback and try SSE again). */
  retry: () => void
  /** Stop retrying SSE and refresh through the plain-text endpoint. */
  switchToPolling: () => void
}

export type LogStreamTransport = 'sse' | 'polling' | 'closed'

export interface UseLogStreamOptions {
  /** True once the stream is no longer wanted (the deploy is terminal). */
  closed?: boolean
  /** Plain-text endpoint to poll when SSE cannot be established. */
  pollUrl?: string
  /** Disconnect while the tab is hidden, freeing one of the host's few connections. */
  pauseWhenHidden?: boolean
}

// Failed opens before the proxy is assumed to be buffering or blocking SSE.
const POLL_FALLBACK_AFTER_FAILURES = 3
const POLL_INTERVAL_MS = 3000
const MAX_RETRY_DELAY_MS = 15000
// Short tab switches keep the connection.
export const HIDDEN_DISCONNECT_MS = 5000

// Ring buffer sized to the last 5,000-10,000 lines; full history stays
// queryable from the backend log store per 4.8, this is just the
// live-tail window. Shared by both consumers: a
// long-running app container can realistically produce far more total
// output over its lifetime than a single build ever does, but the same
// cap is still the right call for a *live-tail* window specifically
// (older lines belong to the persisted, searchable store, not this
// in-memory buffer, for either consumer).
const MAX_BUFFERED_LINES = 8000

// Fallback flush for a hidden tab, where animation frames do not run.
const FLUSH_FALLBACK_MS = 250

interface ParsedLogEvent {
  line: string
  stream: 'stdout' | 'stderr' | 'system'
  at?: number
}

interface RawLogEventPayload {
  line: string
  stream?: unknown
  at?: unknown
}

function isRawLogEventPayload(value: unknown): value is RawLogEventPayload {
  return (
    typeof value === 'object' &&
    value !== null &&
    'line' in value &&
    typeof value.line === 'string'
  )
}

export function parseRunStatus(raw: string): AppRunStatus | null {
  try {
    const parsed: unknown = JSON.parse(raw)
    if (
      typeof parsed === 'object' &&
      parsed !== null &&
      'running' in parsed &&
      typeof parsed.running === 'boolean'
    ) {
      return parsed as AppRunStatus
    }
  } catch {
    // A malformed status event is ignored rather than breaking the stream.
  }
  return null
}

export function parseEventPayload(raw: string): ParsedLogEvent {
  try {
    const parsed: unknown = JSON.parse(raw)
    if (isRawLogEventPayload(parsed)) {
      let stream: ParsedLogEvent['stream'] = 'stdout'
      if (parsed.stream === 'stderr') {
        stream = 'stderr'
      } else if (parsed.stream === 'system') {
        stream = 'system'
      }
      const at = parseLogTime(parsed.at)
      return at === undefined
        ? { line: parsed.line, stream }
        : { line: parsed.line, stream, at }
    }
  } catch {
    // Not JSON: fall through and treat the whole payload as a bare line.
  }
  return { line: raw, stream: 'stdout' }
}

function sameLine(a: ParsedLogEvent, b: ParsedLogEvent): boolean {
  return (
    a.line === b.line &&
    a.stream === b.stream &&
    (a.at === undefined || b.at === undefined || a.at === b.at)
  )
}

/**
 * A replay starts anywhere inside what is buffered and must run to its end.
 * Returns the events that are new; a partial match is held until it either
 * reaches the buffer end (a duplicate) or diverges (all of it was new).
 */
function createReplayFilter(
  buffered: ParsedLogEvent[],
): (event: ParsedLogEvent) => ParsedLogEvent[] {
  let starts: number[] | null = null
  let offset = 0
  let held: ParsedLogEvent[] = []
  let done = false
  return (event) => {
    if (done) return [event]
    const candidates = starts ?? buffered.map((_, i) => i)
    starts = candidates.filter((start) => {
      const expected = buffered[start + offset]
      return expected !== undefined && sameLine(expected, event)
    })
    if (starts.length === 0) {
      done = true
      return [...held, event]
    }
    offset += 1
    held.push(event)
    if (starts.some((start) => start + offset === buffered.length)) held = []
    return []
  }
}

// The download endpoint the poll fallback reads writes "<stream> <line>".
function parsePolledLine(raw: string): ParsedLogEvent {
  const match = /^(stdout|stderr|system) (.*)$/.exec(raw)
  if (!match) return { line: raw, stream: 'stdout' }
  return {
    line: match[2] ?? '',
    stream: match[1] as ParsedLogEvent['stream'],
  }
}

export function useLogStream(
  url: string,
  options: UseLogStreamOptions = {},
): UseLogStreamResult {
  const { closed = false, pollUrl, pauseWhenHidden = false } = options
  const canPoll = Boolean(pollUrl)
  const [lines, setLines] = useState<LogLine[]>([])
  const [connectionState, setConnectionState] =
    useState<LogStreamConnectionState>('connecting')
  const [isPaused, setIsPaused] = useState(false)
  const [runStatus, setRunStatus] = useState<AppRunStatus | null>(null)
  const [lastEventAt, setLastEventAt] = useState<number | null>(null)
  const [retryAt, setRetryAt] = useState<number | null>(null)
  const [polling, setPolling] = useState(false)
  const [retryNonce, setRetryNonce] = useState(0)
  const [hidden, setHidden] = useState(false)
  const nextIdRef = useRef(0)
  const linesRef = useRef<LogLine[]>([])
  const urlRef = useRef(url)
  const latestUrlRef = useRef(url)
  useLayoutEffect(() => {
    latestUrlRef.current = url
  }, [url])
  // Reset during render (React's "adjust state on prop change" pattern), not
  // in the effect, so the new stream never races stale state.
  const [urlForReset, setUrlForReset] = useState(url)
  if (url !== urlForReset) {
    setUrlForReset(url)
    setLines([])
    setConnectionState('connecting')
    setIsPaused(false)
    setRunStatus(null)
    setLastEventAt(null)
    setRetryAt(null)
    setPolling(false)
  }

  useEffect(() => {
    if (!pauseWhenHidden) return
    let timer: number | undefined
    const onChange = () => {
      window.clearTimeout(timer)
      if (document.visibilityState === 'hidden') {
        timer = window.setTimeout(() => {
          setHidden(true)
          setRetryAt(null)
          setConnectionState('connecting')
        }, HIDDEN_DISCONNECT_MS)
      } else {
        setHidden(false)
      }
    }
    onChange()
    document.addEventListener('visibilitychange', onChange)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', onChange)
    }
  }, [pauseWhenHidden])

  useEffect(() => {
    if (closed || polling || hidden) return
    if (urlRef.current !== url) {
      urlRef.current = url
      linesRef.current = []
    }
    // Lines already rendered (manual retry) must not be appended twice.
    let bufferedLines: LogLine[] = linesRef.current
    nextIdRef.current = (bufferedLines.at(-1)?.id ?? -1) + 1

    // The server has no Last-Event-ID resume, so a reconnect replays recent
    // lines: filter the ones already buffered.
    let hasConnectedOnce = bufferedLines.length > 0
    let replayFilter: ((event: ParsedLogEvent) => ParsedLogEvent[]) | null =
      null
    let failures = 0
    let source: EventSource | null = null
    let timer: number | undefined
    let disposed = false

    // One state update per frame: a chatty app would otherwise copy the whole
    // buffer and re-render once per message.
    let pending: LogLine[] = []
    let frame: number | undefined
    let fallback: number | undefined
    const cancelFlush = () => {
      if (frame !== undefined) window.cancelAnimationFrame(frame)
      window.clearTimeout(fallback)
      frame = undefined
      fallback = undefined
    }
    const flush = () => {
      cancelFlush()
      if (pending.length === 0) return
      const next = bufferedLines.concat(pending).slice(-MAX_BUFFERED_LINES)
      pending = []
      bufferedLines = next
      linesRef.current = next
      setLines(next)
    }
    const push = ({ line, stream, at }: ParsedLogEvent) => {
      const id = nextIdRef.current
      nextIdRef.current += 1
      pending.push(
        at === undefined ? { id, line, stream } : { id, line, stream, at },
      )
      if (fallback !== undefined) return
      frame = window.requestAnimationFrame(flush)
      fallback = window.setTimeout(flush, FLUSH_FALLBACK_MS)
    }

    const connect = () => {
      const es = new EventSource(url)
      source = es

      es.onopen = () => {
        failures = 0
        setRetryAt(null)
        setConnectionState('open')
        setLastEventAt(Date.now())
        if (hasConnectedOnce) {
          flush()
          replayFilter = createReplayFilter(bufferedLines)
        }
        hasConnectedOnce = true
      }

      es.onerror = () => {
        if (disposed) return
        setConnectionState('error')
        failures += 1
        // With nothing to poll, giving up on SSE would stop the tail for good.
        if (
          canPoll &&
          !hasConnectedOnce &&
          failures >= POLL_FALLBACK_AFTER_FAILURES
        ) {
          es.close()
          setRetryAt(null)
          setPolling(true)
          return
        }
        if (es.readyState === EventSource.CLOSED) {
          const delay = Math.min(
            POLL_INTERVAL_MS * 2 ** (failures - 1),
            MAX_RETRY_DELAY_MS,
          )
          setRetryAt(Date.now() + delay)
          timer = window.setTimeout(() => {
            setRetryAt(null)
            connect()
          }, delay)
        } else {
          setRetryAt(Date.now() + POLL_INTERVAL_MS)
        }
      }

      es.onmessage = (event: MessageEvent<string>) => {
        setLastEventAt(Date.now())
        const parsed = parseEventPayload(event.data)

        for (const next of replayFilter ? replayFilter(parsed) : [parsed]) {
          push(next)
        }
      }

      es.addEventListener('status', (event: MessageEvent<string>) => {
        const status = parseRunStatus(event.data)
        if (status) setRunStatus(status)
      })
    }

    connect()

    return () => {
      disposed = true
      window.clearTimeout(timer)
      source?.close()
      // Lines still waiting for a frame must survive a retry or a close, but
      // never leak into the stream of a different url.
      if (latestUrlRef.current === url) flush()
      else cancelFlush()
    }
  }, [url, closed, polling, hidden, retryNonce, canPoll])

  useEffect(() => {
    if (!polling || !pollUrl) return
    let cancelled = false
    const tick = async () => {
      try {
        const res = await fetch(pollUrl, { credentials: 'same-origin' })
        if (!res.ok || cancelled) return
        const text = await res.text()
        if (cancelled) return
        const next = text
          .split('\n')
          .filter((l) => l.length > 0)
          // Ids stay absolute so line links survive the window cap.
          .map((raw, id) => ({ id, ...parsePolledLine(raw) }))
          .slice(-MAX_BUFFERED_LINES)
        linesRef.current = next
        nextIdRef.current = (next.at(-1)?.id ?? -1) + 1
        setLines(next)
        setLastEventAt(Date.now())
      } catch {
        // The next tick retries; the badge keeps showing the last event time.
      }
    }
    void tick()
    if (closed) return
    const stop = setVisibleInterval(() => void tick(), POLL_INTERVAL_MS)
    return () => {
      cancelled = true
      stop()
    }
  }, [polling, pollUrl, closed])

  const pause = useCallback(() => {
    setIsPaused(true)
  }, [])

  const resume = useCallback(() => {
    setIsPaused(false)
  }, [])

  const retry = useCallback(() => {
    setPolling(false)
    setRetryAt(null)
    setConnectionState('connecting')
    setRetryNonce((n) => n + 1)
  }, [])

  const switchToPolling = useCallback(() => {
    setRetryAt(null)
    setPolling(true)
  }, [])

  const transport: LogStreamTransport = closed
    ? 'closed'
    : polling
      ? 'polling'
      : 'sse'

  return {
    lines,
    connectionState,
    isPaused,
    pause,
    resume,
    runStatus,
    transport,
    lastEventAt,
    retryAt,
    retry,
    switchToPolling,
  }
}
