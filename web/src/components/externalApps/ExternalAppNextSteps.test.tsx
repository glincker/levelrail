import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import type { ExternalApp } from '../../queries/externalApps'
import { ExternalAppNextSteps } from './ExternalAppNextSteps'

const app: ExternalApp = {
  name: 'blog',
  status: 'running',
  running: 1,
  containers: [],
  claimed_at: '2026-12-25T00:00:00Z',
}

describe('ExternalAppNextSteps', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('offers a first backup and says what will not happen', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('volumes')
                ? [{ name: 'data', path: '/data', backups: [] }]
                : [],
            ),
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ExternalAppNextSteps app={app} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByRole('link', { name: 'Take the first backup' }),
    ).toHaveAttribute('href', '#external-backups')
    expect(
      screen.getByText('Create, recreate or remove its containers.'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Add a domain' })).toBeNull()
  })
})
