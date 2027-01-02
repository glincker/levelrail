import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { BucketShareDialog } from './BucketShareDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BucketShareDialog', () => {
  it('announces a failed link request', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    renderWithQueryI18n(
      <BucketShareDialog
        bucketId="b1"
        method="PUT"
        initialKey="in/report.csv"
        onClose={() => {}}
      />,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Create link' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('boom')
  })

  it('requests an upload link with the chosen expiry', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            url: 'https://s3.test/signed',
            method: 'PUT',
            expires_at: '2026-12-26T00:00:00Z',
          }),
          { status: 200 },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <BucketShareDialog
        bucketId="b1"
        method="PUT"
        initialKey="in/"
        onClose={() => {}}
      />,
    )
    const user = userEvent.setup()
    const create = screen.getByRole('button', { name: 'Create link' })
    expect(create).toBeDisabled()
    await user.type(screen.getByLabelText('File key'), 'report.csv')
    await user.click(screen.getByLabelText('Link expires after'))
    await user.click(await screen.findByRole('option', { name: /1 day|24/ }))
    await user.click(create)
    expect(
      await screen.findByText('https://s3.test/signed'),
    ).toBeInTheDocument()
    expect(fetchMock.mock.calls[0]?.[1]?.body).toBe(
      JSON.stringify({
        key: 'in/report.csv',
        method: 'PUT',
        expires_seconds: 86400,
      }),
    )
  })
})
