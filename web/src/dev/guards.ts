// DEV only: scenario safety nets for transports the fetch wrapper cannot see.
const API_PREFIX = '/api/v1/'

function apiPath(raw: string | URL): string | null {
  try {
    const url = new URL(String(raw), window.location.origin)
    return url.host === window.location.host &&
      url.pathname.startsWith(API_PREFIX)
      ? url.pathname
      : null
  } catch {
    return null
  }
}

// Swallows XHR writes to the API with a fake success so uploads never reach a live backend.
export function installXhrGuard(
  onMutation: (method: string, path: string) => void,
): () => void {
  const proto = XMLHttpRequest.prototype
  // eslint-disable-next-line @typescript-eslint/unbound-method -- restored and called with the instance as this
  const realOpen = proto.open
  // eslint-disable-next-line @typescript-eslint/unbound-method -- restored and called with the instance as this
  const realSend = proto.send
  const meta = new WeakMap<XMLHttpRequest, { method: string; path: string }>()

  proto.open = function (
    this: XMLHttpRequest,
    method: string,
    url: string | URL,
    ...rest: unknown[]
  ) {
    const path = apiPath(url)
    const m = method.toUpperCase()
    if (path && m !== 'GET' && m !== 'HEAD') meta.set(this, { method: m, path })
    return (realOpen as (...a: unknown[]) => void).call(
      this,
      method,
      url,
      ...rest,
    )
  }

  proto.send = function (
    this: XMLHttpRequest,
    body?: Document | XMLHttpRequestBodyInit | null,
  ) {
    const hit = meta.get(this)
    if (!hit) return realSend.call(this, body)
    onMutation(hit.method, hit.path)
    const parsed = this.responseType === 'json' ? {} : '{}'
    const fake = {
      readyState: 4,
      status: 200,
      statusText: 'OK',
      responseText:
        this.responseType === '' || this.responseType === 'text' ? '{}' : '',
      response: parsed,
    }
    for (const [k, v] of Object.entries(fake)) {
      Object.defineProperty(this, k, { value: v, configurable: true })
    }
    queueMicrotask(() => {
      for (const type of ['load', 'loadend'])
        this.upload.dispatchEvent(new Event(type))
      for (const type of ['readystatechange', 'load', 'loadend'])
        this.dispatchEvent(new Event(type))
    })
  }

  return () => {
    proto.open = realOpen
    proto.send = realSend
  }
}

// Refuses API sockets (terminal, console) in a scenario; other sockets such as HMR still work.
export function installWebSocketGuard(): () => void {
  const Real = window.WebSocket
  window.WebSocket = new Proxy(Real, {
    construct(target, args: [string | URL, (string | string[])?]) {
      if (apiPath(args[0])) {
        throw new DOMException(
          'WebSocket to /api/v1 is disabled while a dev scenario is active',
          'SecurityError',
        )
      }
      return Reflect.construct(target, args)
    },
  })
  return () => {
    window.WebSocket = Real
  }
}

// Replaces API event streams with an inert stub (no network, never fires) so shell hooks keep working.
class InertEventSource extends EventTarget {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  readonly CONNECTING = 0
  readonly OPEN = 1
  readonly CLOSED = 2
  readyState = 2
  readonly url: string
  readonly withCredentials: boolean
  onopen: ((ev: Event) => unknown) | null = null
  onmessage: ((ev: MessageEvent) => unknown) | null = null
  onerror: ((ev: Event) => unknown) | null = null
  constructor(url: string | URL, init?: EventSourceInit) {
    super()
    this.url = String(url)
    this.withCredentials = init?.withCredentials ?? false
  }
  close(): void {
    this.readyState = 2
  }
}

export function installEventSourceGuard(): () => void {
  const Real = window.EventSource
  window.EventSource = new Proxy(Real, {
    construct(target, args: [string | URL, EventSourceInit?]) {
      if (apiPath(args[0])) return new InertEventSource(args[0], args[1])
      return Reflect.construct(target, args)
    },
  })
  return () => {
    window.EventSource = Real
  }
}
