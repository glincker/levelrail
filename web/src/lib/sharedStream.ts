// One server stream per URL for all tabs: the tab holding a Web Lock reads it and relays over
// BroadcastChannel. Closing that tab frees the lock, so another takes over.

export interface SharedStream {
  readonly readyState: number
  onopen: ((e: Event) => void) | null
  onmessage: ((e: MessageEvent<string>) => void) | null
  onerror: ((e: Event) => void) | null
  addEventListener: (
    type: string,
    listener: (e: MessageEvent<string>) => void,
  ) => void
  close: () => void
}

type Relay =
  | { kind: 'hello' }
  | { kind: 'open' }
  | { kind: 'error'; closed: boolean }
  | { kind: 'event'; type: string; data: string }

const CONNECTING = 0
const OPEN = 1
const CLOSED = 2

class RelayedStream implements SharedStream {
  readyState = CONNECTING
  onopen: SharedStream['onopen'] = null
  onmessage: SharedStream['onmessage'] = null
  onerror: SharedStream['onerror'] = null

  private listeners = new Map<string, Set<(e: MessageEvent<string>) => void>>()
  private channel: BroadcastChannel
  private abort = new AbortController()
  private source: EventSource | null = null
  private release: (() => void) | null = null
  private followed = false
  // The last value of each named event, replayed to a tab that joins late.
  private last = new Map<string, string>()

  private url: string
  private named: readonly string[]

  constructor(url: string, named: readonly string[]) {
    this.url = url
    this.named = named
    this.channel = new BroadcastChannel(`stream:${url}`)
    this.channel.onmessage = (m: MessageEvent<Relay>) => this.receive(m.data)
    this.channel.postMessage({ kind: 'hello' } satisfies Relay)
    navigator.locks
      .request(`stream:${url}`, { signal: this.abort.signal }, () =>
        this.lead(),
      )
      .catch(() => {
        // close() aborted the wait for the lock.
      })
  }

  addEventListener(
    type: string,
    listener: (e: MessageEvent<string>) => void,
  ): void {
    const set = this.listeners.get(type) ?? new Set()
    set.add(listener)
    this.listeners.set(type, set)
  }

  close(): void {
    this.readyState = CLOSED
    this.abort.abort()
    this.source?.close()
    this.source = null
    this.release?.()
    this.release = null
    this.channel.close()
  }

  private lead(): Promise<void> {
    if (this.abort.signal.aborted) return Promise.resolve()
    // Events sent between the old leader closing and this connect are lost: say so first.
    if (this.followed) this.publish({ kind: 'error', closed: false })
    return new Promise<void>((resolve) => {
      this.release = resolve
      const es = new EventSource(this.url)
      this.source = es
      es.onopen = () => this.publish({ kind: 'open' })
      es.onerror = () =>
        this.publish({
          kind: 'error',
          closed: es.readyState === EventSource.CLOSED,
        })
      es.onmessage = (m: MessageEvent<string>) =>
        this.publish({ kind: 'event', type: 'message', data: m.data })
      for (const type of this.named) {
        es.addEventListener(type, (m: MessageEvent<string>) => {
          this.last.set(type, m.data)
          this.publish({ kind: 'event', type, data: m.data })
        })
      }
    })
  }

  private publish(msg: Relay): void {
    if (this.readyState === CLOSED && !this.source) return
    this.channel.postMessage(msg)
    this.apply(msg)
  }

  private receive(msg: Relay): void {
    if (msg.kind === 'hello') {
      if (!this.source || this.source.readyState !== EventSource.OPEN) return
      this.channel.postMessage({ kind: 'open' } satisfies Relay)
      for (const [type, data] of this.last) {
        this.channel.postMessage({ kind: 'event', type, data } satisfies Relay)
      }
      return
    }
    if (this.source) return
    this.followed = true
    this.apply(msg)
  }

  private apply(msg: Relay): void {
    if (msg.kind === 'open') {
      if (this.readyState === OPEN) return
      this.readyState = OPEN
      this.onopen?.(new Event('open'))
    } else if (msg.kind === 'error') {
      this.readyState = msg.closed ? CLOSED : CONNECTING
      this.onerror?.(new Event('error'))
    } else if (msg.kind === 'event') {
      const e = new MessageEvent<string>(msg.type, { data: msg.data })
      if (msg.type === 'message') this.onmessage?.(e)
      else this.listeners.get(msg.type)?.forEach((fn) => fn(e))
    }
  }
}

/** named lists the server's named events. Without Web Locks each tab keeps its own EventSource. */
export function openSharedStream(
  url: string,
  named: readonly string[] = [],
): SharedStream {
  if (
    typeof BroadcastChannel === 'undefined' ||
    typeof navigator === 'undefined' ||
    !navigator.locks
  ) {
    return new EventSource(url)
  }
  return new RelayedStream(url, named)
}

// ref: 8745bebf9627
