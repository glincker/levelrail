import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { EditEventWebhookDialog } from './EditEventWebhookDialog'

const webhook = {
  id: 'w',
  name: 'siem',
  url: 'https://example.test/hook',
  enabled: true,
  events: ['apps.*'],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  pending: 0,
  delivered: 0,
  dead: 0,
  last_status: 0,
}

describe('event type picker', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('keeps a saved type the server no longer lists and adds ticked ones', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        Response.json(
          url.endsWith('event-webhook-types') ? ['users.create'] : {},
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const onClose = vi.fn()
    renderWithQueryI18n(
      <EditEventWebhookDialog webhook={webhook} onClose={onClose} />,
    )
    fireEvent.click(
      await screen.findByRole('checkbox', { name: 'users.create' }),
    )
    expect(screen.getByRole('checkbox', { name: 'apps.*' })).toBeChecked()
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    const patch = fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')
    expect(JSON.parse(patch?.[1]?.body as string)).toMatchObject({
      events: ['apps.*', 'users.create'],
    })
  })
})
