import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EventWebhookDeliveries } from './EventWebhookDeliveries'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => {
  vi.unstubAllGlobals()
})

function delivery(id: string, state: string, eventType: string) {
  return {
    id,
    webhook_id: 'w1',
    event_id: id,
    event_type: eventType,
    state,
    attempts: 1,
    response_status: 200,
    next_attempt_at: '2026-10-16T10:00:00Z',
    created_at: '2026-10-16T10:00:00Z',
    updated_at: '2026-10-16T10:00:00Z',
  }
}

describe('EventWebhookDeliveries filters', () => {
  it('narrows by state and shows a readable time', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve([
              delivery('a', 'delivered', 'deploy.succeeded'),
              delivery('b', 'dead', 'deploy.failed'),
            ]),
        }),
      ),
    )
    renderWithQueryI18n(<EventWebhookDeliveries webhookId="w1" />)

    await user.click(
      await screen.findByRole('combobox', { name: 'Filter by state' }),
    )
    await user.click(
      await screen.findByRole('option', { name: 'Dead lettered' }),
    )

    expect(screen.getByText('deploy.failed')).toBeInTheDocument()
    expect(screen.queryByText('deploy.succeeded')).not.toBeInTheDocument()
    expect(screen.queryByText(/2026-10-16T10:00:00Z/)).not.toBeInTheDocument()
  })
})
