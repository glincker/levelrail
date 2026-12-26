import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { ExternalAppPage } from './ExternalAppPage'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => false }))

const app = {
  name: 'blog',
  compose_project: 'blog',
  status: 'running',
  running: 1,
  claimed_at: '2026-01-01T00:00:00Z',
  containers: [
    {
      name: 'blog-web-1',
      service: 'web',
      image: 'ghost:5',
      state: 'running',
      ports: [],
      update: { available: true, checked_at: '2026-01-01T00:00:00Z' },
    },
  ],
}

describe('ExternalAppPage', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows the compose commands when a newer image exists', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(url.endsWith('/external-apps/blog') ? app : []),
          ),
        ),
      ),
    )
    await renderInRouter(<ExternalAppPage name="blog" />)
    expect(await screen.findByText('Newer image available')).toBeInTheDocument()
    // Highlighting splits the command into spans, so match the block's text.
    expect(screen.getByRole('group', { name: 'Command' })).toHaveTextContent(
      'docker compose pull web && docker compose up -d web',
    )
  })
})
