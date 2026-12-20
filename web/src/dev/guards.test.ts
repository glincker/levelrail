import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  installEventSourceGuard,
  installWebSocketGuard,
  installXhrGuard,
} from './guards'

describe('transport guards', () => {
  const undo: Array<() => void> = []
  afterEach(() => undo.splice(0).forEach((u) => u()))

  it('swallows an XHR write to the API with a fake success', async () => {
    const onMutation = vi.fn()
    undo.push(installXhrGuard(onMutation))
    const xhr = new XMLHttpRequest()
    const done = new Promise<void>((resolve) =>
      xhr.addEventListener('load', () => resolve()),
    )
    xhr.open('POST', '/api/v1/assets/upload')
    xhr.send('x')
    await done
    expect(xhr.status).toBe(200)
    expect(onMutation).toHaveBeenCalledWith('POST', '/api/v1/assets/upload')
  })

  it('refuses API sockets but not others', () => {
    undo.push(installWebSocketGuard())
    expect(
      () =>
        new window.WebSocket(
          `ws://${window.location.host}/api/v1/apps/x/terminal`,
        ),
    ).toThrow(/disabled/)
  })

  it('hands API event streams an inert stub instead of throwing', () => {
    class Fake {}
    const real = window.EventSource
    window.EventSource = Fake as unknown as typeof EventSource
    undo.push(() => {
      window.EventSource = real
    })
    undo.push(installEventSourceGuard())
    const es = new window.EventSource('/api/v1/apps/x/events')
    expect(es).not.toBeInstanceOf(Fake)
    expect(es.readyState).toBe(2)
    expect(() => {
      es.addEventListener('message', () => undefined)
      es.close()
    }).not.toThrow()
  })
})
