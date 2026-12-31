import { readFileSync } from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { describe, expect, it, vi } from 'vitest'

const source = readFileSync(
  path.resolve(import.meta.dirname, '../../public/push-sw.js'),
  'utf8',
)
const origin = 'https://dash.example'

interface FakeEvent {
  data?: { json: () => unknown }
  action?: string
  notification?: {
    close: () => void
    data?: { url?: unknown; ackUrl?: unknown }
  }
  waitUntil: (work: Promise<unknown>) => void
}

function loadWorker(windows: { url: string; focus: () => Promise<void> }[]) {
  const handlers = new Map<string, (event: FakeEvent) => void>()
  const openWindow = vi.fn(() => Promise.resolve())
  const showNotification = vi.fn(() => Promise.resolve())
  const self = {
    location: { origin },
    addEventListener: (name: string, fn: (event: FakeEvent) => void) =>
      handlers.set(name, fn),
    clients: { matchAll: () => Promise.resolve(windows), openWindow },
    registration: { showNotification },
  }
  runInNewContext(source, { self, URL })
  const fire = async (name: string, event: Partial<FakeEvent>) => {
    let work: Promise<unknown> = Promise.resolve()
    handlers.get(name)?.({
      ...event,
      waitUntil: (p) => {
        work = p
      },
    })
    await work
  }
  const click = (url: unknown) =>
    fire('notificationclick', {
      notification: { close: () => {}, data: { url } },
    })
  return { fire, click, openWindow, showNotification }
}

describe('offline notice', () => {
  function fetchHandler(language: string) {
    let handler: ((event: unknown) => void) | undefined
    const self = {
      location: { origin },
      navigator: { language },
      addEventListener: (name: string, fn: (event: unknown) => void) => {
        if (name === 'fetch') handler = fn
      },
    }
    const fetch = () => Promise.reject(new TypeError('offline'))
    runInNewContext(source, { self, URL, Response, fetch })
    return (mode: string, pathname: string) => {
      let reply: Promise<Response> | undefined
      handler?.({
        request: { mode, url: `${origin}${pathname}` },
        respondWith: (r: Promise<Response>) => {
          reply = r
        },
      })
      return reply
    }
  }

  it.each([
    ['fr-FR', 'Vous êtes hors ligne'],
    ['nl', 'You are offline'],
  ])('answers a failed page load in %s', async (language, title) => {
    const reply = await fetchHandler(language)('navigate', '/apps')
    expect(reply?.status).toBe(503)
    expect(await reply?.text()).toContain(title)
  })

  it('leaves API replies and assets alone', () => {
    const run = fetchHandler('en')
    expect(run('cors', '/assets/a.js')).toBeUndefined()
    expect(run('navigate', '/api/v1/export')).toBeUndefined()
  })
})

describe('push service worker', () => {
  it('offers acknowledge only for a same origin link and just opens it', async () => {
    const worker = loadWorker([])
    for (const ackUrl of ['/alerts?ack=r1', '//evil.example/x']) {
      await worker.fire('push', { data: { json: () => ({ ackUrl }) } })
    }
    const shown = worker.showNotification.mock.calls as unknown as [
      string,
      { actions: unknown[] },
    ][]
    expect(shown.map(([, o]) => o.actions.length)).toEqual([1, 0])
    await worker.fire('notificationclick', {
      action: 'ack',
      notification: {
        close: () => {},
        data: { url: '/alerts', ackUrl: '/alerts?ack=r1' },
      },
    })
    expect(worker.openWindow).toHaveBeenCalledWith(`${origin}/alerts?ack=r1`)
  })

  it('shows the payload tag and keeps the url for the click', async () => {
    const worker = loadWorker([])
    await worker.fire('push', {
      data: { json: () => ({ title: 'T', url: '/alerts', tag: 'alert-1' }) },
    })
    expect(worker.showNotification).toHaveBeenCalledWith(
      'T',
      expect.objectContaining({ tag: 'alert-1', data: { url: '/alerts' } }),
    )
  })

  it('opens a relative path on its own origin', async () => {
    const worker = loadWorker([{ url: `${origin}/`, focus: vi.fn() }])
    await worker.click('/apps/web/deploys/d1/logs')
    expect(worker.openWindow).toHaveBeenCalledWith(
      `${origin}/apps/web/deploys/d1/logs`,
    )
  })

  it('focuses a window already on the target', async () => {
    const focus = vi.fn(() => Promise.resolve())
    const worker = loadWorker([{ url: `${origin}/alerts`, focus }])
    await worker.click('/alerts')
    expect(focus).toHaveBeenCalled()
    expect(worker.openWindow).not.toHaveBeenCalled()
  })

  it.each([
    'https://evil.example/x',
    '//evil.example/x',
    '/\\evil.example',
    '/\t/evil.example',
    'javascript:alert(1)',
    'alerts',
    42,
    undefined,
  ])('never follows %j', async (url) => {
    const worker = loadWorker([])
    await worker.click(url)
    expect(worker.openWindow).toHaveBeenCalledWith('/')
  })
})
