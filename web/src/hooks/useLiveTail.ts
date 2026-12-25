import { useCallback, useEffect, useRef, useState } from 'react'
import { parseEventPayload } from './useLogStream'

// A browser allows six HTTP/1.1 connections per host, so the default leaves
// room for the rest of the page. The server caps streams on its own.
export const MAX_TAIL_APPS = Number(
  import.meta.env.VITE_LIVE_TAIL_MAX_APPS ?? 4,
)
const MAX_LINES = Number(import.meta.env.VITE_LIVE_TAIL_MAX_LINES ?? 1000)
const BACKFILL_LINES = 50
// Chatty apps would otherwise render once per line.
const FLUSH_MS = 250

export interface TailLine {
  id: number
  app: string
  line: string
  stream: 'stdout' | 'stderr' | 'system'
  at: number
}

export type TailState = 'connecting' | 'open' | 'reconnecting' | 'closed'

/** Follows the per-app log streams of several apps. Each app keeps its own connection, so the server checks read access for every one. */
export function useLiveTail(apps: string[]) {
  const [lines, setLines] = useState<TailLine[]>([])
  const [states, setStates] = useState<Record<string, TailState>>({})
  const sources = useRef(new Map<string, EventSource>())
  const pending = useRef<TailLine[]>([])
  const nextId = useRef(0)

  const drop = useCallback((app: string) => {
    sources.current.get(app)?.close()
    sources.current.delete(app)
    pending.current = pending.current.filter((l) => l.app !== app)
  }, [])

  const open = useCallback((app: string) => {
    const es = new EventSource(
      `/api/v1/apps/${encodeURIComponent(app)}/logs/stream?tail=${String(BACKFILL_LINES)}`,
    )
    sources.current.set(app, es)
    const setState = (s: TailState) => {
      if (sources.current.get(app) !== es) return
      setStates((prev) => (prev[app] === s ? prev : { ...prev, [app]: s }))
    }
    let lastAt = 0
    let replayUntil = 0
    es.onopen = () => {
      // The server replays recent lines on every connect; skip the known ones.
      replayUntil = lastAt
      setState('open')
    }
    es.onerror = () => {
      setState(es.readyState === EventSource.CLOSED ? 'closed' : 'reconnecting')
    }
    es.onmessage = (event: MessageEvent<string>) => {
      if (sources.current.get(app) !== es) return
      const { line, stream, at } = parseEventPayload(event.data)
      if (at !== undefined && at <= replayUntil) return
      if (at !== undefined) lastAt = Math.max(lastAt, at)
      pending.current.push({
        id: nextId.current++,
        app,
        line,
        stream,
        at: at ?? Date.now(),
      })
      if (pending.current.length > MAX_LINES) pending.current.shift()
    }
  }, [])

  useEffect(() => {
    for (const app of [...sources.current.keys()]) {
      if (!apps.includes(app)) drop(app)
    }
    for (const app of apps.slice(0, MAX_TAIL_APPS)) {
      if (!sources.current.has(app)) open(app)
    }
  }, [apps, drop, open])

  useEffect(() => {
    const map = sources.current
    return () => {
      map.forEach((es) => {
        es.close()
      })
      map.clear()
    }
  }, [])

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (pending.current.length === 0) return
      const batch = pending.current
      pending.current = []
      setLines((prev) =>
        [...prev, ...batch]
          .sort((a, b) => a.at - b.at || a.id - b.id)
          .slice(-MAX_LINES),
      )
    }, FLUSH_MS)
    return () => {
      window.clearInterval(timer)
    }
  }, [])

  /** Forgets an app's lines, so adding it again does not show them twice. */
  const forget = useCallback(
    (app: string) => {
      drop(app)
      setLines((prev) => prev.filter((l) => l.app !== app))
      setStates((prev) =>
        Object.fromEntries(Object.entries(prev).filter(([k]) => k !== app)),
      )
    },
    [drop],
  )

  const retry = useCallback(
    (app: string) => {
      forget(app)
      open(app)
    },
    [forget, open],
  )

  return { lines, states, forget, retry }
}
