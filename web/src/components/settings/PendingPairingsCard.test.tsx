import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { PendingPairingsCard } from './PendingPairingsCard'

afterEach(() => vi.unstubAllGlobals())

describe('PendingPairingsCard', () => {
  it('revokes a pairing only after confirming', async () => {
    const methods: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        methods.push(init?.method ?? 'GET')
        return Promise.resolve(
          Response.json([
            {
              kind: 'cli',
              id: 'p1',
              created_at: '2026-12-29T00:00:00Z',
              expires_at: '2026-12-29T01:00:00Z',
            },
          ]),
        )
      }),
    )
    renderWithQueryI18n(<PendingPairingsCard />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Revoke' }))
    expect(await screen.findByText('Revoke this pairing code?')).toBeVisible()
    expect(methods).not.toContain('DELETE')
  })
})
