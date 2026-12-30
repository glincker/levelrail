import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { RaiseLogBudgetAction } from './RaiseLogBudgetAction'

const mocks = vi.hoisted(() => ({ mutate: vi.fn() }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { from?: number; to?: number }) =>
      opts?.to === undefined ? key : `${key} ${opts.from} ${opts.to}`,
  }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/logBudgets', () => ({
  useLogBudget: () => ({
    data: { effective_max_bytes: 100 * 1024 * 1024 },
    error: null,
  }),
  useSetLogBudget: () => ({
    mutate: mocks.mutate,
    isPending: false,
    error: new Error('refused by server'),
  }),
}))
vi.mock('@/components/ui/confirm-dialog', () => ({
  ConfirmDialog: (p: {
    description: string
    error?: string
    onConfirm: () => void
  }) => (
    <div>
      <p>{p.description}</p>
      <p>{p.error}</p>
      <button type="button" onClick={p.onConfirm}>
        confirm
      </button>
    </div>
  ),
}))

describe('RaiseLogBudgetAction', () => {
  beforeEach(() => {
    mocks.mutate.mockReset()
  })

  it('doubles the budget only after the confirm', async () => {
    render(
      <RaiseLogBudgetAction
        item={{} as AttentionItem}
        feed={{ subject: 'web' } as unknown as AttentionFeedItem}
      />,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate).not.toHaveBeenCalled()
    expect(
      screen.getByText('logBudget.description 100 200'),
    ).toBeInTheDocument()
    expect(screen.getByText('refused by server')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'confirm' }))
    expect(mocks.mutate).toHaveBeenCalledWith(200, expect.anything())
  })
})
