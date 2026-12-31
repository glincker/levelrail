import { act } from 'react'
import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useLogStream, type LogLine } from './useLogStream'

// jsdom has no native EventSource; this stub gives a test direct control
// over onopen/onmessage the same way real backends drive it: an initial
// backfill burst, then live lines, and (via a second emitOpen on the
// same instance) a reconnect exactly as the browser's own EventSource
// reuses one object across a network drop rather than constructing a
// new one.
class StubEventSource {
  static instances: StubEventSource[] = []
  url: string
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: ((event: MessageEvent<string>) => void) | null = null

  constructor(url: string) {
    this.url = url
    StubEventSource.instances.push(this)
  }

  close(): void {
    // no-op: nothing to assert on close for these tests
  }

  addEventListener(): void {
    // named status events are covered by LiveLogViewer.test.tsx
  }

  emitOpen(): void {
    this.onopen?.()
  }

  readyState = 0

  emitMessage(data: string): void {
    this.onmessage?.({ data } as MessageEvent<string>)
  }

  emitError(): void {
    this.onerror?.()
  }
}

function logEvent(
  line: string,
  stream: 'stdout' | 'stderr' = 'stdout',
): string {
  return JSON.stringify({ line, stream })
}

function latestSource(): StubEventSource {
  const source = StubEventSource.instances[StubEventSource.instances.length - 1]
  if (!source) throw new Error('no StubEventSource was constructed')
  return source
}

function LogProbe({ url }: { url: string }) {
  const { lines, connectionState } = useLogStream(url)
  return (
    <div>
      <p>state:{connectionState}</p>
      <p>lines:{lines.map((l) => l.line).join('|')}</p>
    </div>
  )
}

// Lines land once per frame, so tests run the frame by hand.
function tick(fn: () => void): void {
  act(() => {
    fn()
    vi.advanceTimersByTime(300)
  })
}

describe('useLogStream', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    StubEventSource.instances = []
  })

  it('does not suppress anything on the very first connection', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    render(<LogProbe url="http://test/logs" />)
    const source = latestSource()

    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
    })

    screen.getByText('state:open')
    screen.getByText('lines:line 1')
  })

  it('drops a reconnect backfill burst that duplicates already-rendered lines', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    render(<LogProbe url="http://test/logs" />)
    const source = latestSource()

    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
      source.emitMessage(logEvent('line 2'))
    })
    screen.getByText('lines:line 1|line 2')

    // A network blip: EventSource reuses the same instance and fires
    // onopen again once reconnected. Neither real backend supports
    // Last-Event-ID resume (see useLogStream.ts's own doc comment), so
    // the server resends its whole backfill/replay burst verbatim
    // before anything genuinely new.
    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
      source.emitMessage(logEvent('line 2'))
      source.emitMessage(logEvent('line 3'))
    })

    screen.getByText('lines:line 1|line 2|line 3')
  })

  it('falls back to appending verbatim once the resumed burst diverges from what is buffered', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    render(<LogProbe url="http://test/logs" />)
    const source = latestSource()

    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
    })

    // The gap was long enough that nothing in the resumed burst matches
    // what's already buffered (e.g. the backfill window rolled past it
    // entirely): the mismatch on the very first compared line must not
    // swallow it.
    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('a completely different line'))
    })

    screen.getByText('lines:line 1|a completely different line')
  })

  it('stops comparing, and appends everything, once the overlap is exhausted', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    render(<LogProbe url="http://test/logs" />)
    const source = latestSource()

    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
    })

    // Resent burst is longer than what's buffered (one line): the
    // matching first line is dropped, then the rest is genuinely new
    // and must all still be appended, not lost.
    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('line 1'))
      source.emitMessage(logEvent('line 2'))
      source.emitMessage(logEvent('line 3'))
    })

    screen.getByText('lines:line 1|line 2|line 3')
  })

  it('keeps the server timestamp when the event carries one', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    function AtProbe() {
      const { lines } = useLogStream('/at')
      return (
        <p>
          at:{lines.map((l) => (l.at === undefined ? 'none' : l.at)).join('|')}
        </p>
      )
    }
    render(<AtProbe />)
    const source = latestSource()
    tick(() => {
      source.emitOpen()
      source.emitMessage(
        JSON.stringify({
          line: 'a',
          stream: 'stdout',
          at: '2026-11-12T12:00:00Z',
        }),
      )
      source.emitMessage(logEvent('b'))
    })
    expect(
      screen.getByText(`at:${Date.UTC(2026, 10, 12, 12, 0, 0)}|none`),
    ).toBeInTheDocument()
  })

  function renderCounted() {
    vi.stubGlobal('EventSource', StubEventSource)
    const seen = { renders: 0, lines: [] as LogLine[] }
    const count = () => {
      seen.renders += 1
    }
    const keep = (lines: LogLine[]) => {
      seen.lines = lines
    }
    function Probe() {
      const { lines } = useLogStream('/counted')
      count()
      keep(lines)
      return null
    }
    render(<Probe />)
    return seen
  }

  it('adds only the new lines of a capped replay, keeping repeats', () => {
    const seen = renderCounted()
    const source = latestSource()
    const all = Array.from({ length: 520 }, (_, i) =>
      i % 3 === 0 ? 'tick' : `line ${i}`,
    )
    tick(() => {
      source.emitOpen()
      for (const l of all.slice(0, 500)) source.emitMessage(logEvent(l))
    })
    tick(() => {
      source.emitOpen()
      for (const l of all.slice(320)) source.emitMessage(logEvent(l))
    })
    expect(seen.lines.map((l) => l.line)).toEqual(all)
  })

  it('batches a burst into one update, keeping order, cap and ids', () => {
    const seen = renderCounted()
    const source = latestSource()
    act(() => {
      source.emitOpen()
    })
    const before = seen.renders
    tick(() => {
      for (let i = 0; i < 9000; i++) source.emitMessage(logEvent(`n${i}`))
    })
    expect(seen.renders - before).toBeLessThanOrEqual(2)
    expect(seen.lines).toHaveLength(8000)
    expect(seen.lines[0]).toMatchObject({ id: 1000, line: 'n1000' })
    expect(seen.lines.at(-1)).toMatchObject({ id: 8999, line: 'n8999' })
  })

  it('keeps trying SSE when there is no endpoint to poll', () => {
    vi.stubGlobal('EventSource', StubEventSource)
    render(<LogProbe url="http://test/logs" />)
    const source = latestSource()

    tick(() => {
      source.emitError()
      source.emitError()
      source.emitError()
    })
    tick(() => {
      source.emitOpen()
      source.emitMessage(logEvent('back'))
    })

    screen.getByText('state:open')
    screen.getByText('lines:back')
  })

  it('splits polled download text into stream and line', async () => {
    vi.stubGlobal('EventSource', StubEventSource)
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response('stdout ok\nstderr boom\nplain text\n')),
      ),
    )
    function PollProbe() {
      const { lines } = useLogStream('/poll', { pollUrl: '/download' })
      return <p>{lines.map((l) => `${l.stream}:${l.line}`).join('|')}</p>
    }
    render(<PollProbe />)
    const source = latestSource()
    await act(async () => {
      source.emitError()
      source.emitError()
      source.emitError()
      await vi.advanceTimersByTimeAsync(10)
    })
    screen.getByText('stdout:ok|stderr:boom|stdout:plain text')
  })
})

describe('useLogStream pauseWhenHidden', () => {
  function HiddenProbe() {
    const { lines } = useLogStream('/s', { pauseWhenHidden: true })
    return <p>lines:{lines.map((l) => l.line).join('|')}</p>
  }

  function setVisibility(state: DocumentVisibilityState): void {
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state)
    document.dispatchEvent(new Event('visibilitychange'))
  }

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('EventSource', StubEventSource)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    StubEventSource.instances = []
  })

  it('closes after a delay and reconnects without duplicating lines', () => {
    const close = vi.spyOn(StubEventSource.prototype, 'close')
    render(<HiddenProbe />)
    tick(() => {
      latestSource().emitOpen()
      latestSource().emitMessage(logEvent('a'))
    })
    act(() => {
      setVisibility('hidden')
      vi.advanceTimersByTime(1000)
    })
    expect(close).not.toHaveBeenCalled()
    act(() => {
      vi.advanceTimersByTime(5000)
    })
    expect(close).toHaveBeenCalledTimes(1)
    act(() => {
      setVisibility('visible')
    })
    expect(StubEventSource.instances).toHaveLength(2)
    tick(() => {
      latestSource().emitOpen()
      latestSource().emitMessage(logEvent('a'))
      latestSource().emitMessage(logEvent('b'))
    })
    expect(screen.getByText('lines:a|b')).toBeDefined()
  })
})
