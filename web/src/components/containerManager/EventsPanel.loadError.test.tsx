import { act, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EventsPanel } from './EventsPanel'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

class FailingSource {
  static last: FailingSource | null = null
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: (() => void) | null = null
  constructor() {
    FailingSource.last = this
  }
  close() {}
}

afterEach(() => vi.unstubAllGlobals())

describe('events panel', () => {
  it('says the feed failed instead of waiting for events', () => {
    vi.stubGlobal('EventSource', FailingSource)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('[]')))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <EventsPanel />
      </QueryClientProvider>,
    )
    act(() => FailingSource.last?.onerror?.())
    expect(screen.queryByText('events.empty')).toBeNull()
    expect(
      screen.getByRole('button', { name: /retry|try again/i }),
    ).toBeTruthy()
  })
})
