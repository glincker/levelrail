import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { ExternalLaunchTile } from './ExternalLaunchTile'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

describe('ExternalLaunchTile', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('starts a stopped app', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response('{}')))
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(
      <ul>
        <ExternalLaunchTile
          app={{
            name: 'blog',
            status: 'stopped',
            running: 0,
            containers: [],
            claimed_at: '',
          }}
          domains={[]}
        />
      </ul>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Start blog' }))
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      '/api/v1/external-apps/blog/start',
    )
  })
})
