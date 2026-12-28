import { useCallback, useEffect, useRef, useState } from 'react'

// Live feed of GET /api/v1/system/docker/events (root only SSE).
export interface DockerEvent {
  id: number
  time: string
  type: string
  action: string
  name: string
  app?: string
  node?: string
  exit_code?: number
  dropped?: number
}

export type DockerEventsState = 'connecting' | 'open' | 'error' | 'forbidden'

const MAX_EVENTS = 200

export function dockerEventsUrl(app: string, node: string): string {
  const url = new URL('/api/v1/system/docker/events', window.location.origin)
  if (app) url.searchParams.set('app', app)
  if (node) url.searchParams.set('node', node)
  return url.toString()
}

// While paused the stream stays open but new events are held back, so resume shows nothing missed.
export function useDockerEvents(app: string, node: string, enabled: boolean) {
  const [events, setEvents] = useState<DockerEvent[]>([])
  const [state, setState] = useState<DockerEventsState>('connecting')
  const [paused, setPaused] = useState(false)
  const pausedRef = useRef(false)
  const held = useRef<DockerEvent[]>([])
  const nextId = useRef(0)
  const [attempt, setAttempt] = useState(0)
  const reconnect = useCallback(() => {
    setState('connecting')
    setAttempt((n) => n + 1)
  }, [])

  useEffect(() => {
    if (!enabled) return
    const source = new EventSource(dockerEventsUrl(app, node))
    // A fresh connection (first or after a filter change) starts from an empty list.
    source.onopen = () => {
      held.current = []
      setEvents([])
      setState('open')
    }
    source.onerror = () => setState('error')
    source.onmessage = (msg: MessageEvent<string>) => {
      let parsed: Omit<DockerEvent, 'id'>
      try {
        parsed = JSON.parse(msg.data) as Omit<DockerEvent, 'id'>
      } catch {
        return
      }
      nextId.current += 1
      const ev: DockerEvent = { ...parsed, id: nextId.current }
      if (pausedRef.current) {
        held.current = [ev, ...held.current].slice(0, MAX_EVENTS)
        return
      }
      setEvents((prev) => [ev, ...prev].slice(0, MAX_EVENTS))
    }
    return () => source.close()
  }, [app, node, enabled, attempt])

  const pause = useCallback(() => {
    pausedRef.current = true
    setPaused(true)
  }, [])
  const resume = useCallback(() => {
    pausedRef.current = false
    setPaused(false)
    const pending = held.current
    held.current = []
    if (pending.length > 0) {
      setEvents((prev) => [...pending, ...prev].slice(0, MAX_EVENTS))
    }
  }, [])

  return { events, state, paused, pause, resume, reconnect }
}

// ref: 3598c83d22f6
