import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { EventWebhookCard } from './EventWebhookCard'

const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/clipboard', () => ({ copyText }))

describe('EventWebhookCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says why the newest delivery failed without opening the log', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        Response.json([
          {
            id: 'd',
            webhook_id: 'w',
            event_id: 'e',
            event_type: 'apps.deploy',
            state: 'dead',
            attempts: 5,
            response_status: 0,
            last_error: 'dial tcp: connection refused',
            next_attempt_at: '2026-01-01T00:00:00Z',
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ]),
      ),
    )
    await renderInRouter(
      <EventWebhookCard
        webhook={{
          id: 'w',
          name: 'siem',
          url: 'https://example.test/events',
          enabled: true,
          events: [],
          created_at: '2026-01-01T00:00:00Z',
          updated_at: '2026-01-01T00:00:00Z',
          pending: 0,
          delivered: 0,
          dead: 1,
          last_status: 0,
        }}
      />,
    )
    expect(await screen.findByText(/connection refused/)).toBeInTheDocument()
  })

  const paused = {
    id: 'w',
    name: 'siem',
    url: 'https://example.test/events',
    enabled: false,
    events: [],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    pending: 0,
    delivered: 0,
    dead: 0,
    last_status: 0,
  }

  it('rotates the secret only after confirming', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementation(() =>
        Promise.resolve(
          Response.json({ ...paused, signing_secret: 'whsec_new' }),
        ),
      )
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(<EventWebhookCard webhook={paused} />)
    await userEvent.click(screen.getByRole('button', { name: 'New secret' }))
    const confirm = await screen.findByRole('button', {
      name: 'Replace secret',
    })
    expect(fetchMock).not.toHaveBeenCalled()
    await userEvent.click(confirm)
    expect(await screen.findByText('whsec_new')).toBeInTheDocument()
  })

  it('says paused events are not sent later, only while paused', async () => {
    vi.stubGlobal('fetch', vi.fn())
    const view = await renderInRouter(<EventWebhookCard webhook={paused} />)
    expect(screen.getByText(/are not sent later/)).toBeInTheDocument()
    view.unmount()
    await renderInRouter(
      <EventWebhookCard webhook={{ ...paused, enabled: true }} />,
    )
    expect(screen.queryByText(/are not sent later/)).not.toBeInTheDocument()
  })

  it('copies the webhook URL', async () => {
    await renderInRouter(<EventWebhookCard webhook={paused} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Copy URL of siem' }),
    )
    expect(copyText).toHaveBeenCalledWith(
      'https://example.test/events',
      expect.any(Function),
    )
  })
})
