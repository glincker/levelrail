import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { EditEventWebhookDialog } from './EditEventWebhookDialog'

const saved = {
  id: 'w',
  name: 'siem',
  url: 'https://example.test/old',
  enabled: true,
  events: ['apps.*'],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  pending: 0,
  delivered: 0,
  dead: 0,
  last_status: 0,
}

describe('EditEventWebhookDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('patches the changed endpoint and clears the event filter', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(Response.json({})))
    vi.stubGlobal('fetch', fetchMock)
    const onClose = vi.fn()
    renderWithQueryI18n(
      <EditEventWebhookDialog onClose={onClose} webhook={saved} />,
    )
    fireEvent.change(screen.getByLabelText('Endpoint URL'), {
      target: { value: 'https://example.test/new' },
    })
    fireEvent.change(screen.getByLabelText('Event types'), {
      target: { value: '' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    const patch = fetchMock.mock.calls.find((c) => c[1]?.method === 'PATCH')
    expect(JSON.parse(patch?.[1]?.body as string)).toEqual({
      name: 'siem',
      url: 'https://example.test/new',
      events: [],
    })
  })

  it('asks before discarding an edit', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(Response.json({}))),
    )
    const onClose = vi.fn()
    renderWithQueryI18n(
      <EditEventWebhookDialog onClose={onClose} webhook={saved} />,
    )
    fireEvent.change(screen.getByLabelText('Endpoint URL'), {
      target: { value: 'https://example.test/new' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(
      await screen.findByRole('button', { name: 'Keep editing' }),
    ).toBeVisible()
    expect(onClose).not.toHaveBeenCalled()
  })
})
