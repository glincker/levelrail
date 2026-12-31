import '@/test/allI18n'
import { StrictMode } from 'react'
import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { AppTerminal } from './AppTerminal'

vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    rows = 24
    cols = 80
    options = {}
    loadAddon = vi.fn()
    open = vi.fn()
    focus = vi.fn()
    write = vi.fn()
    dispose = vi.fn()
    onData = () => ({ dispose: vi.fn() })
    onBinary = () => ({ dispose: vi.fn() })
    onResize = () => ({ dispose: vi.fn() })
  },
}))
vi.mock('@xterm/addon-fit', () => ({
  FitAddon: class {
    fit = vi.fn()
  },
}))

class FakeSocket {
  static readonly OPEN = 1
  static all: FakeSocket[] = []
  readyState = 0
  onopen: (() => void) | null = null
  onmessage: (() => void) | null = null
  onerror: (() => void) | null = null
  onclose: (() => void) | null = null
  close = vi.fn()
  send = vi.fn()
  constructor() {
    FakeSocket.all.push(this)
  }
}

beforeEach(() => {
  FakeSocket.all = []
  vi.stubGlobal('WebSocket', FakeSocket)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe = vi.fn()
      disconnect = vi.fn()
    },
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('ignores the error of a replaced socket once the new one is connected', () => {
  render(
    <StrictMode>
      <AppTerminal name="web" debugCopyId="dbg1" />
    </StrictMode>,
  )
  expect(FakeSocket.all).toHaveLength(2)
  const [replaced, current] = FakeSocket.all as [FakeSocket, FakeSocket]
  act(() => {
    // Closing a socket that is still connecting makes the browser fire error.
    replaced.onerror?.()
    current.onopen?.()
  })
  expect(screen.getByText('Connected')).toBeInTheDocument()
  expect(screen.queryByText('The terminal connection failed.')).toBeNull()

  act(() => {
    current.onerror?.()
  })
  expect(
    screen.getByText('The terminal connection failed.'),
  ).toBeInTheDocument()
})

it('describes the container the shell really runs in', () => {
  render(<AppTerminal name="web" description="Inside the copy" />)
  expect(screen.getByText('Inside the copy')).toBeInTheDocument()
  expect(screen.queryByText(/this app's running container/)).toBeNull()
})

it('sends the current size once the socket opens', () => {
  render(<AppTerminal name="web" debugCopyId="dbg1" />)
  const socket = FakeSocket.all.at(-1) as FakeSocket
  act(() => {
    socket.onopen?.()
  })
  expect(socket.send).toHaveBeenCalledWith(
    JSON.stringify({ type: 'resize', rows: 24, cols: 80 }),
  )
})

it('says the session is recorded once the server reports it', async () => {
  render(<AppTerminal name="web" debugCopyId="dbg1" />)
  const socket = FakeSocket.all.at(-1) as FakeSocket
  expect(screen.queryByText(/This session is recorded/)).toBeNull()
  act(() => {
    const deliver = socket.onmessage as unknown as (e: { data: string }) => void
    deliver({ data: '{"type":"recording"}' })
  })
  expect(
    await screen.findByText(/This session is recorded/),
  ).toBeInTheDocument()
})
