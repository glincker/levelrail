import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { PendingJoinTokensCard } from './PendingJoinTokensCard'

const mutate = vi.fn()

vi.mock('../../queries/nodeJoinTokens', () => ({
  usePendingJoinTokens: () => ({
    data: [
      { id: 't1', expires_at: '2026-12-25T00:00:00Z' },
      { id: 't2', expires_at: '2026-12-25T00:00:00Z' },
    ],
  }),
  useRevokeJoinTokens: () => ({ mutate, isPending: false }),
}))

describe('PendingJoinTokensCard', () => {
  it('asks before revoking every token', async () => {
    render(<PendingJoinTokensCard />)
    await userEvent.click(
      screen.getByRole('button', { name: /revokeAll|Revoke all/ }),
    )
    expect(mutate).not.toHaveBeenCalled()
  })
})
