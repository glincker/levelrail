import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { DatabaseAppLogins } from './DatabaseAppLogins'

describe('DatabaseAppLogins', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says the linked apps failed to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    await renderInRouter(<DatabaseAppLogins database="db" />)
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeInTheDocument()
  })
})
