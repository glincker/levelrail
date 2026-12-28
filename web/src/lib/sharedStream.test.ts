import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { openSharedStream } from './sharedStream'

class FakeSource {
  static CLOSED = 2
  static OPEN = 1
  static all: FakeSource[] = []
  readyState = 0
  closed = false
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: ((m: { data: string }) => void) | null = null
  url: string
  constructor(url: string) {
    this.url = url
    FakeSource.all.push(this)
  }
  addEventListener() {}
  close() {
    this.closed = true
  }
}

class FakeChannel {
  static all = new Set<FakeChannel>()
  onmessage: ((m: { data: unknown }) => void) | null = null
  name: string
  constructor(name: string) {
    this.name = name
    FakeChannel.all.add(this)
  }
  postMessage(data: unknown) {
    for (const c of FakeChannel.all) {
      if (c !== this && c.name === this.name) c.onmessage?.({ data })
    }
  }
  close() {
    FakeChannel.all.delete(this)
  }
}

function fakeLocks() {
  let tail: Promise<unknown> = Promise.resolve()
  return {
    request: (
      _name: string,
      opts: { signal: AbortSignal },
      cb: () => Promise<void>,
    ) => {
      const run = tail.then(() => (opts.signal.aborted ? undefined : cb()))
      tail = run.catch(() => undefined)
      return run
    },
  }
}

const settle = () => new Promise((r) => setTimeout(r, 0))

describe('openSharedStream', () => {
  beforeEach(() => {
    FakeSource.all = []
    FakeChannel.all.clear()
    vi.stubGlobal('EventSource', FakeSource)
    vi.stubGlobal('BroadcastChannel', FakeChannel)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('keeps one server stream for three tabs and hands it over on close', async () => {
    vi.stubGlobal('navigator', { locks: fakeLocks() })
    const got: string[] = []
    const tabs = [0, 1, 2].map((i) => {
      const s = openSharedStream('/s')
      s.onmessage = (m) => got.push(`${String(i)}:${m.data}`)
      return s
    })
    await settle()
    expect(FakeSource.all).toHaveLength(1)
    FakeSource.all[0]?.onmessage?.({ data: 'a' })
    expect(got.sort()).toEqual(['0:a', '1:a', '2:a'])

    tabs[0]?.close()
    await settle()
    expect(FakeSource.all).toHaveLength(2)
    expect(FakeSource.all[0]?.closed).toBe(true)
    got.length = 0
    FakeSource.all[1]?.onmessage?.({ data: 'b' })
    expect(got.sort()).toEqual(['1:b', '2:b'])
  })

  it('opens its own stream where Web Locks is missing', () => {
    vi.stubGlobal('navigator', {})
    openSharedStream('/s')
    openSharedStream('/s')
    expect(FakeSource.all).toHaveLength(2)
  })
})
