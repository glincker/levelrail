import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { FIX_ACTIONS } from './registry'
import { ResumeStatusWebhookAction } from './ResumeStatusWebhookAction'
import type { FixActionProps } from './shared'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
const mutate = vi.fn()
vi.mock('@/queries/statusPage', () => ({
  useStatusWebhookAction: () => ({
    mutate,
    error: null,
    isPending: false,
    isSuccess: false,
  }),
}))

describe('ResumeStatusWebhookAction', () => {
  it('resumes the webhook of the item', async () => {
    expect(FIX_ACTIONS.status_webhook_paused).toBe(ResumeStatusWebhookAction)
    const props = {
      item: {},
      feed: { subject: 'wh1', params: { name: 'ops' } },
    } as unknown as FixActionProps
    renderWithQueryI18n(<ResumeStatusWebhookAction {...props} />)
    await userEvent.click(
      await screen.findByRole('button', {
        name: 'Resume the status webhook ops',
      }),
    )
    expect(mutate).toHaveBeenCalledWith(
      { id: 'wh1', action: 'resume' },
      expect.anything(),
    )
  })
})
