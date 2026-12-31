import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import { RestartPendingAction } from './RestartPendingAction'

const mocks = vi.hoisted(() => ({
  mutate: vi.fn(),
  can: true,
  pending: true,
  error: null as Error | null,
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => mocks.can }),
}))
vi.mock('@/components/ui/button', () => ({
  Button: ({ onClick }: { onClick: () => void }) => (
    <button type="button" onClick={onClick}>
      go
    </button>
  ),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/appTimeline', () => ({
  usePendingChanges: () => ({
    data: { pending: mocks.pending },
    error: null,
  }),
  useApplyPending: () => ({
    mutate: mocks.mutate,
    isPending: false,
    isSuccess: false,
    error: mocks.error,
  }),
}))

const view = () =>
  render(
    <RestartPendingAction
      item={{} as AttentionItem}
      feed={{ params: { app: 'web' } } as unknown as AttentionFeedItem}
    />,
  )

describe('RestartPendingAction', () => {
  beforeEach(() => {
    Object.assign(mocks, { can: true, pending: true, error: null })
    mocks.mutate.mockClear()
  })

  it('applies pending changes and shows a refusal', async () => {
    mocks.error = new Error('deploys are frozen')
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate).toHaveBeenCalledOnce()
    expect(screen.getByRole('alert')).toHaveTextContent('deploys are frozen')
  })

  it.each([
    ['nothing is pending', { pending: false }],
    ['the caller cannot deploy', { can: false }],
  ])('has no button when %s', (_, state) => {
    Object.assign(mocks, state)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
