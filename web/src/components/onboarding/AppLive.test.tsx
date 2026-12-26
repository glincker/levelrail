import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

import { AppLive } from './AppLive'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppLive', () => {
  it('offers Retry when the app list fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), {
            status: 500,
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      ),
    )
    render(
      <Wrap>
        <AppLive name="web" since={Date.now()} />
      </Wrap>,
    )
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeInTheDocument()
  })
})
