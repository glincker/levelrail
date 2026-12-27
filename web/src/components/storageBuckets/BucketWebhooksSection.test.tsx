import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { BucketWebhooksSection } from './BucketWebhooksSection'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('BucketWebhooksSection', () => {
  it('creates a webhook and shows the signing secret once', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json(
              {
                id: 'w2',
                url: 'https://x.test/h',
                events: ['object.created'],
                prefix: '',
                created_at: '2026-12-13T00:00:00Z',
                signing_secret: 'whsec_abc',
              },
              201,
            )
          : json([]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<BucketWebhooksSection bucketId="b1" />)
    expect(await screen.findByText('No webhooks yet.')).toBeInTheDocument()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Endpoint URL'), 'https://x.test/h')
    await user.click(screen.getByRole('checkbox', { name: 'Delete' }))
    await user.click(screen.getByRole('button', { name: 'Add webhook' }))
    expect(await screen.findByText('whsec_abc')).toBeInTheDocument()
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(post?.[1]?.body).toBe(
      JSON.stringify({
        url: 'https://x.test/h',
        events: ['object.created'],
        prefix: '',
      }),
    )
    await user.click(screen.getByRole('button', { name: 'Done' }))
    await waitFor(() => {
      expect(screen.queryByText('whsec_abc')).not.toBeInTheDocument()
    })
  })

  it('offers a retry when the list fails to load', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(json({ error: 'boom' }, 403)))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<BucketWebhooksSection bucketId="b1" />)
    const retry = await screen.findByRole(
      'button',
      { name: 'Retry' },
      { timeout: 4000 },
    )
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})
