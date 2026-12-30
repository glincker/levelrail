import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { SendMissedLogsAction } from './SendMissedLogsAction'

const mocks = vi.hoisted(() => ({ mutate: vi.fn(), allowed: true }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { count?: number; host?: string }) =>
      opts?.host === undefined ? key : `${key} ${opts.count} ${opts.host}`,
  }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => mocks.allowed }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/logDrainResend', () => ({
  useMissedLogs: () => ({
    data: {
      lines: 42,
      max_lines: 1000,
      host: 'logs.example.com',
      plan_id: 'p1',
    },
    error: null,
  }),
  useStartLogResend: () => ({
    mutate: mocks.mutate,
    isPending: false,
    error: null,
  }),
}))
vi.mock('@/components/ui/confirm-dialog', () => ({
  ConfirmDialog: (p: { description: string; onConfirm: () => void }) => (
    <div>
      <p>{p.description}</p>
      <button type="button" onClick={p.onConfirm}>
        confirm
      </button>
    </div>
  ),
}))

function renderAction() {
  return render(
    <SendMissedLogsAction
      item={{} as AttentionItem}
      feed={{ subject: 'web' } as unknown as AttentionFeedItem}
    />,
  )
}

describe('SendMissedLogsAction', () => {
  beforeEach(() => {
    mocks.mutate.mockReset()
    mocks.allowed = true
  })

  it('sends the plan only after the confirm', async () => {
    renderAction()
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate).not.toHaveBeenCalled()
    expect(
      screen.getByText('missedLogs.description 42 logs.example.com'),
    ).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'confirm' }))
    expect(mocks.mutate).toHaveBeenCalledWith('p1', expect.anything())
  })

  it('is hidden without permission', () => {
    mocks.allowed = false
    renderAction()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
