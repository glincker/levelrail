import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type { ExternalAppStatus } from '../../queries/externalApps'
import { ExternalAppControls } from './ExternalAppControls'

function show(status: ExternalAppStatus) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ExternalAppControls
        app={{
          name: 'blog',
          status,
          running: 0,
          containers: [],
          claimed_at: '',
        }}
      />
    </QueryClientProvider>,
  )
}

describe('ExternalAppControls', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('starts at once and asks before a stop', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{}')))
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    show('partial')
    await user.click(await screen.findByRole('button', { name: 'Stop blog' }))
    expect(await screen.findByText(/They are not removed/)).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Stop' }))
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/external-apps/blog/stop',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })

  it('offers nothing when the containers are gone', () => {
    show('missing')
    expect(screen.queryByRole('button')).toBeNull()
  })
})
