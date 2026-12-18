import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasLogPeek } from './InfraCanvasLogPeek'

const LOG_PEEK_LINES = 20

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))

class FakeES {
  static CLOSED = 2
  static all: FakeES[] = []
  closed = false
  readyState = 0
  onerror: (() => void) | null = null
  onmessage: ((e: MessageEvent<string>) => void) | null = null
  url: string
  constructor(url: string) {
    this.url = url
    FakeES.all.push(this)
  }
  close() {
    this.closed = true
  }
}

const emit = (es: FakeES, line: string) =>
  act(() =>
    es.onmessage?.({ data: JSON.stringify({ line }) } as MessageEvent<string>),
  )

beforeEach(() => {
  FakeES.all = []
  vi.stubGlobal('EventSource', FakeES)
})
afterEach(() => vi.unstubAllGlobals())

describe('InfraCanvasLogPeek', () => {
  it('opens one stream, caps the buffer, closes on unmount', () => {
    const { unmount } = renderWithQueryI18n(
      <InfraCanvasLogPeek app="web" anchor={null} onClose={() => {}} />,
    )
    expect(FakeES.all).toHaveLength(1)
    for (let i = 0; i < LOG_PEEK_LINES + 5; i++) emit(FakeES.all[0]!, `l${i}`)
    expect(screen.getByRole('log').children).toHaveLength(LOG_PEEK_LINES)
    expect(screen.queryByText('l0')).toBeNull()
    unmount()
    expect(FakeES.all[0]?.closed).toBe(true)
  })

  it('closes on Escape and turns follow off when scrolled up', () => {
    const onClose = vi.fn()
    renderWithQueryI18n(
      <InfraCanvasLogPeek app="web" anchor={null} onClose={onClose} />,
    )
    const box = screen.getByRole('checkbox')
    expect(box).toBeChecked()
    const log = screen.getByRole('log')
    Object.defineProperty(log, 'scrollHeight', { value: 500 })
    log.scrollTop = 0
    fireEvent.scroll(log)
    expect(box).not.toBeChecked()
    fireEvent.keyDown(document.activeElement ?? document.body, {
      key: 'Escape',
    })
    expect(onClose).toHaveBeenCalled()
  })

  it('shows an error line when the stream is refused, not on a transient drop', () => {
    renderWithQueryI18n(
      <InfraCanvasLogPeek app="web" anchor={null} onClose={() => {}} />,
    )
    const es = FakeES.all[0]!
    act(() => es.onerror?.())
    expect(screen.queryByRole('alert')).toBeNull()
    es.readyState = 2
    act(() => es.onerror?.())
    expect(screen.getByRole('alert')).toBeInTheDocument()
  })
})
