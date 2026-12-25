import { screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import AppStopsSection from './AppStopsSection'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

describe('AppStopsSection', () => {
  it('keeps not measured apart from clean and offers a fix only when forced', async () => {
    const items = [
      { app: 'ok', state: 'clean', stops: 3, forced: 0, last_seconds: 1.2 },
      { app: 'far', state: 'not_measured', stops: 0, forced: 0 },
      { app: 'slow', state: 'forced', stops: 4, forced: 2, last_seconds: 10 },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ items })))),
    )
    renderWithQueryI18n(<AppStopsSection />)

    expect(
      await screen.findByText('Forced on the last stop (2 of 4)'),
    ).toBeTruthy()
    expect(screen.getByText('Not measured')).toBeTruthy()
    expect(screen.getAllByText('Clean')).toHaveLength(1)
    expect(screen.getAllByText('Fix on the app')).toHaveLength(1)
  })
})
