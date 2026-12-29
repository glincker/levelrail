import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { PreviewQueueList } from './PreviewQueueList'

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('PreviewQueueList load error', () => {
  it('offers a retry when the load fails', async () => {
    stubStatus(500)
    renderWithQueryI18n(<PreviewQueueList appName="web" />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })

  it('stays hidden on 403', async () => {
    const fetchMock = stubStatus(403)
    const { container } = renderWithQueryI18n(
      <PreviewQueueList appName="web" />,
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })

  it('stays hidden on 501', async () => {
    const fetchMock = stubStatus(501)
    const { container } = renderWithQueryI18n(
      <PreviewQueueList appName="web" />,
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })
})
