import { useEffect } from 'react'
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import {
  CHANGE_TOPIC_KEYS,
  invalidateChangeTopic,
  isChangeTopic,
  type ChangeTopic,
} from '../queries/changeTopics'
import { startIdlePause } from '../lib/idlePause'
import { openSharedStream, type SharedStream } from '../lib/sharedStream'
import { markStreamLive, markStreamStale } from '../lib/connectionStore'
import { applyPingSlowMs } from '../lib/slowLoadHint'
import { checkSessionGone } from '../lib/authBoot'
import { setChangeStreamHealthy, setStreamPolicy } from '../lib/pollTier'

const STREAM_URL = '/api/v1/events/changes'
const RETRY_BASE_MS = 1000
const RETRY_MAX_MS = 30_000
const WATCHDOG_FACTOR = 2.5
// Lists are called out as old after this many silent heartbeats.
const STALE_FACTOR = 2

/** Reads the heartbeat the server announces in each ping, null when absent. */
export function parseHeartbeatMs(raw: string): number | null {
  try {
    const v = JSON.parse(raw) as { heartbeat_ms?: unknown } | null
    const ms = v?.heartbeat_ms
    return typeof ms === 'number' && Number.isFinite(ms) && ms > 0 ? ms : null
  } catch {
    return null
  }
}

export interface StreamPing {
  heartbeatMs: number | null
  liveTopics: ChangeTopic[] | null
  fallbackMs: number | null
  idleMs: number | null
}

const positive = (v: unknown): number | null =>
  typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : null

/** Reads everything a ping announces; absent or malformed fields come back null. */
export function parsePing(raw: string): StreamPing {
  const none = {
    heartbeatMs: null,
    liveTopics: null,
    fallbackMs: null,
    idleMs: null,
  }
  try {
    const v = JSON.parse(raw) as Record<string, unknown> | null
    if (!v) return none
    return {
      heartbeatMs: positive(v.heartbeat_ms),
      liveTopics: Array.isArray(v.live_topics)
        ? v.live_topics.filter(isChangeTopic)
        : null,
      fallbackMs: positive(v.fallback_ms),
      // Zero is a real value here: the operator turned the idle pause off.
      idleMs:
        typeof v.idle_ms === 'number' && v.idle_ms >= 0 ? v.idle_ms : null,
    }
  } catch {
    return none
  }
}

/** Returns the known topics of one stream message, ignoring anything else. */
export function parseChangeTopics(raw: string): ChangeTopic[] {
  try {
    const v = JSON.parse(raw) as { topics?: unknown } | null
    if (!v || !Array.isArray(v.topics)) return []
    return v.topics.filter(isChangeTopic)
  } catch {
    return []
  }
}

/** Observers keep the interval they were mounted with, so a health or policy change re-reads it. */
export function refreshPollIntervals(qc: QueryClient): void {
  for (const query of qc.getQueryCache().getAll()) {
    for (const observer of query.observers) {
      if (observer.options.refetchInterval !== undefined) {
        observer.setOptions(observer.options)
      }
    }
  }
}

/** Keeps one change stream open while signed in; topics invalidate their mapped list keys. */
export function useChangesStream(enabled: boolean): void {
  const qc = useQueryClient()

  useEffect(() => {
    if (!enabled || typeof EventSource === 'undefined') return
    let source: SharedStream | null = null
    let retry: ReturnType<typeof setTimeout> | undefined
    let attempt = 0
    let stopped = false
    let watchdog: ReturnType<typeof setTimeout> | undefined
    let heartbeatMs: number | null = null
    let idleMs = 0
    let dropped = false
    let lastSig = ''
    let staleTimer: ReturnType<typeof setTimeout> | undefined
    let lastHeard = Date.now()
    const armStale = () => {
      clearTimeout(staleTimer)
      if (heartbeatMs === null) return
      staleTimer = setTimeout(
        () => markStreamStale(lastHeard),
        heartbeatMs * STALE_FACTOR,
      )
    }
    const heard = () => {
      lastHeard = Date.now()
      markStreamLive()
      armStale()
    }
    const stopIdle = startIdlePause(() => idleMs)

    const reconnect = (es: SharedStream) => {
      clearTimeout(watchdog)
      setChangeStreamHealthy(false)
      refreshPollIntervals(qc)
      dropped = true
      es.close()
      source = null
      const delay = Math.min(RETRY_BASE_MS * 2 ** attempt, RETRY_MAX_MS)
      attempt += 1
      retry = setTimeout(connect, delay)
    }
    // A stream that goes silent past 2.5 heartbeats is treated as dead.
    const arm = (es: SharedStream) => {
      clearTimeout(watchdog)
      if (heartbeatMs === null) return
      watchdog = setTimeout(() => reconnect(es), heartbeatMs * WATCHDOG_FACTOR)
    }

    const connect = () => {
      if (stopped || document.visibilityState === 'hidden') return
      const es = openSharedStream(STREAM_URL, ['ping'])
      source = es
      es.onopen = () => {
        attempt = 0
        heard()
        setChangeStreamHealthy(true)
        refreshPollIntervals(qc)
        // Writes made while the stream was down sent no nudge, so every list reads once.
        if (dropped) {
          dropped = false
          for (const topic of Object.keys(CHANGE_TOPIC_KEYS)) {
            invalidateChangeTopic(qc, topic as ChangeTopic)
          }
        }
      }
      es.addEventListener('ping', (m: MessageEvent<string>) => {
        const ping = parsePing(m.data)
        applyPingSlowMs(m.data)
        heartbeatMs = ping.heartbeatMs ?? heartbeatMs
        idleMs = ping.idleMs ?? idleMs
        setStreamPolicy({
          ...(ping.liveTopics ? { liveTopics: new Set(ping.liveTopics) } : {}),
          ...(ping.fallbackMs ? { fallbackMs: ping.fallbackMs } : {}),
        })
        const sig = `${ping.liveTopics?.join(',') ?? ''}|${String(ping.fallbackMs)}`
        if (sig !== lastSig) {
          lastSig = sig
          refreshPollIntervals(qc)
        }
        arm(es)
        heard()
      })
      es.onmessage = (m: MessageEvent<string>) => {
        arm(es)
        heard()
        for (const topic of parseChangeTopics(m.data)) {
          invalidateChangeTopic(qc, topic)
        }
      }
      es.onerror = () => {
        setChangeStreamHealthy(false)
        refreshPollIntervals(qc)
        dropped = true
        if (es.readyState === EventSource.CLOSED) {
          // The browser closes a stream for good on a 401, so a revoked session must be noticed here.
          void checkSessionGone()
          reconnect(es)
        }
      }
    }
    connect()
    const onVisibility = () => {
      if (document.visibilityState === 'hidden') {
        clearTimeout(retry)
        clearTimeout(watchdog)
        // A hidden tab drops the stream on purpose, so it is not reported as old.
        clearTimeout(staleTimer)
        markStreamLive()
        source?.close()
        source = null
        setChangeStreamHealthy(false)
      } else if (!source && !stopped) {
        attempt = 0
        dropped = true
        lastHeard = Date.now()
        armStale()
        connect()
      }
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      document.removeEventListener('visibilitychange', onVisibility)
      stopped = true
      stopIdle()
      clearTimeout(retry)
      clearTimeout(watchdog)
      clearTimeout(staleTimer)
      markStreamLive()
      source?.close()
      setChangeStreamHealthy(false)
    }
  }, [enabled, qc])
}
