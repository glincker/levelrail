import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { BuildQueueBanner } from './BuildQueueBanner'
import { BuildQueuePanel } from './BuildQueuePanel'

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

describe('BuildQueueBanner load error', () => {
  it('offers a retry when the load fails', async () => {
    stubStatus(500)
    renderWithQueryI18n(<BuildQueueBanner />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })

  it('stays hidden on 403', async () => {
    const fetchMock = stubStatus(403)
    const { container } = renderWithQueryI18n(<BuildQueueBanner />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })

  it('stays hidden on 501', async () => {
    const fetchMock = stubStatus(501)
    const { container } = renderWithQueryI18n(<BuildQueueBanner />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })

  it('offers a retry in the queue panel', async () => {
    stubStatus(500)
    renderWithQueryI18n(<BuildQueuePanel />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
