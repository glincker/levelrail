import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ExpiredCliCodeNotice } from './ExpiredCliCodeNotice'

afterEach(() => {
  vi.unstubAllGlobals()
})

function stubRequests(codes: string[]) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          codes.map((user_code) => ({
            user_code,
            expires_at: new Date(Date.now() + 60_000).toISOString(),
          })),
        ),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('ExpiredCliCodeNotice', () => {
  it('says the linked code is no longer waiting', async () => {
    stubRequests([])
    renderWithQueryI18n(<ExpiredCliCodeNotice code="ABCD-1234" />)
    expect(await screen.findByRole('alert')).toHaveTextContent('ABCD-1234')
  })

  it('stays quiet while the code is pending', async () => {
    const fetchMock = stubRequests(['ABCD-1234'])
    renderWithQueryI18n(<ExpiredCliCodeNotice code="ABCD-1234" />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
