import { act, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { setSlowLoadHintMs } from '../../lib/slowLoadHint'
import { SlowLoadHint } from './slow-load-hint'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

describe('SlowLoadHint', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows only after the configured delay', () => {
    setSlowLoadHintMs(2000)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SlowLoadHint />
      </QueryClientProvider>,
    )
    expect(screen.queryByText('slowLoad.retry')).toBeNull()
    act(() => {
      vi.advanceTimersByTime(1999)
    })
    expect(screen.queryByText('slowLoad.retry')).toBeNull()
    act(() => {
      vi.advanceTimersByTime(2)
    })
    expect(screen.getByText('slowLoad.retry')).toBeTruthy()
  })
})
