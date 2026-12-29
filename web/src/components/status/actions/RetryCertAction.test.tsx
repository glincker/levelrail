import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import { RetryCertAction } from './RetryCertAction'

let root = true
const refresh = vi.fn()
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root }))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => refresh }))

const view = () =>
  renderWithQueryI18n(
    <RetryCertAction
      item={{} as AttentionItem}
      feed={
        {
          subject: 'a.example.com',
          params: { app: 'web' },
        } as unknown as AttentionFeedItem
      }
    />,
  )

afterEach(() => {
  root = true
  refresh.mockClear()
  vi.unstubAllGlobals()
})

describe('RetryCertAction', () => {
  it('shows the server refusal and refreshes the feed', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        Response.json({ error: 'rate limited' }, { status: 429 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    view()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Request again' }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('rate limited')
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/domains/a.example.com/cert/renew',
      expect.objectContaining({ method: 'POST' }),
    )
    await waitFor(() => {
      expect(refresh).toHaveBeenCalled()
    })
  })

  it('is hidden without root', () => {
    root = false
    view()
    expect(screen.queryByRole('button')).toBeNull()
  })
})
