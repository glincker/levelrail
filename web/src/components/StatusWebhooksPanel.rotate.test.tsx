import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { StatusWebhooksPanel } from './StatusWebhooksPanel'

afterEach(() => vi.unstubAllGlobals())

const hook = {
  id: 'h1',
  label: 'Ops',
  url: 'https://example.com/hook',
  events: [],
  paused: false,
}

describe('StatusWebhooksPanel rotate', () => {
  it('rotates the secret only after a confirm', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') posts.push(url)
        const body = url.endsWith('/status-page/webhooks') ? [hook] : hook
        return Promise.resolve(
          new Response(JSON.stringify(body), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<StatusWebhooksPanel />)
    await user.click(
      await screen.findByRole('button', { name: 'Rotate secret' }),
    )
    await screen.findByText('Rotate the signing secret for Ops?')
    expect(posts).toEqual([])
    await user.click(screen.getByRole('button', { name: 'Rotate secret' }))
    await waitFor(() => {
      expect(posts[0]).toContain('/webhooks/h1/rotate')
    })
  })
})
