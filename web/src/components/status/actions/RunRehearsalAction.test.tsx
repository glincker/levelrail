import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import { RunRehearsalAction } from './RunRehearsalAction'

const mocks = vi.hoisted(() => ({ mutate: vi.fn(), can: true }))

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
vi.mock('@/queries/controlPlaneDr', () => ({
  useStartRecoveryRehearsal: () => ({
    mutate: mocks.mutate,
    isPending: false,
    isSuccess: false,
    data: undefined,
    error: null,
  }),
}))

const view = (state: string) =>
  render(
    <RunRehearsalAction
      item={{} as AttentionItem}
      feed={{ params: { state } } as unknown as AttentionFeedItem}
    />,
  )

describe('RunRehearsalAction', () => {
  it('runs a failed rehearsal again', async () => {
    view('failed')
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate).toHaveBeenCalledOnce()
  })

  it('has no button for a missed target or without the ability', () => {
    view('over_target')
    mocks.can = false
    view('stale')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
