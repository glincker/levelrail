import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { WallboardCard } from './WallboardCard'

afterEach(() => vi.unstubAllGlobals())

describe('WallboardCard', () => {
  it('revokes a link only after confirming', async () => {
    const methods: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        methods.push(init?.method ?? 'GET')
        return Promise.resolve(
          Response.json({
            links: [
              { id: 'w1', name: 'Lobby', expires_at: '2027-01-01T00:00:00Z' },
            ],
          }),
        )
      }),
    )
    renderWithQueryI18n(<WallboardCard />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Revoke' }))
    expect(await screen.findByText('Revoke the link for Lobby?')).toBeVisible()
    expect(methods).not.toContain('DELETE')
  })
})
