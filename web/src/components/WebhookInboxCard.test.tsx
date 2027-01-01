import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { WebhookInboxCard } from './WebhookInboxCard'
import { jsonResponse } from '../test/newSurfacesI18n'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ search }: { search: { q: string } }) => (
    <a href={`/settings/security-runtime?q=${search.q}`}>setting</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const hook = {
  id: 'h1',
  name: 'gh',
  mode: 'github',
  target_path: '/',
  enabled: true,
  created_at: '2026-10-10T10:00:00Z',
}

describe('WebhookInboxCard', () => {
  it('explains that the inbox must be turned on when there are no hooks', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse([], 200))),
    )
    renderWithQueryI18n(<WebhookInboxCard appName="web" />)
    expect(await screen.findByText(/webhook_inbox\.enabled/)).toBeVisible()
    expect(screen.getByRole('link')).toHaveAttribute(
      'href',
      '/settings/security-runtime?q=webhook_inbox.enabled',
    )
  })

  it('shows the inbox URL and secret after creating a hook', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? jsonResponse(
                { ...hook, url_path: '/api/v1/hooks/inbox/h1/tok' },
                201,
              )
            : jsonResponse([], 200),
        ),
      ),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<WebhookInboxCard appName="web" />)
    await user.click(screen.getByRole('button', { name: 'New inbox hook' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText('Name'), 'gh')
    await user.click(
      within(dialog).getByRole('button', { name: 'Create hook' }),
    )
    expect(
      await screen.findByText(/\/api\/v1\/hooks\/inbox\/h1\/tok$/),
    ).toBeVisible()
    expect(screen.getByText(/^[0-9a-f]{64}$/)).toBeVisible()
  })

  it('shows why the last sender was refused', async () => {
    const refused = {
      ...hook,
      last_refusal: {
        reason: 'bad_signature',
        count: 14,
        at: new Date().toISOString(),
      },
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse([refused], 200))),
    )
    renderWithQueryI18n(<WebhookInboxCard appName="web" />)
    expect(
      await screen.findByText(/Last refused: bad signature\. Times: 14/),
    ).toBeVisible()
  })

  it('deletes only after the confirmation', async () => {
    const fetchMock = vi.fn((_: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? new Response(null, { status: 204 })
          : jsonResponse([hook], 200),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const deletes = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    const user = userEvent.setup()
    renderWithQueryI18n(<WebhookInboxCard appName="web" />)
    await user.click(await screen.findByRole('button', { name: 'Delete' }))
    const dialog = await screen.findByRole('dialog')
    expect(deletes()).toHaveLength(0)
    await user.click(within(dialog).getByRole('button', { name: 'Delete' }))
    await waitFor(() => {
      expect(deletes()).toHaveLength(1)
    })
  })
})
