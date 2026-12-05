import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AckAlertPrompt } from './AckAlertPrompt'

const mutate = vi.fn()
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({}),
  useRouterState: () => 'r1',
}))
vi.mock('../../queries/inbox', () => ({
  useInbox: () => ({
    isPending: false,
    isError: false,
    data: {
      pages: [
        [
          { id: 'a', rule_id: 'r1', rule_name: 'CPU high', read: false },
          { id: 'b', rule_id: 'r2', rule_name: 'Other', read: false },
        ],
      ],
    },
  }),
  useMarkInboxRead: () => ({ mutate, isPending: false }),
}))

describe('AckAlertPrompt', () => {
  it('writes only after confirm, and only for the linked rule', () => {
    render(<AckAlertPrompt />)
    expect(mutate).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'ack.confirm' }))
    expect(mutate).toHaveBeenCalledWith({ ids: ['a'] }, expect.anything())
  })
})
