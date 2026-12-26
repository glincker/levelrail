import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { ExternalAppBackups } from './ExternalAppBackups'

describe('ExternalAppBackups', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('says why there is nothing to back up and lists skipped folders', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('include=skipped')
                ? [
                    {
                      name: '',
                      container: 'blog',
                      path: '/config',
                      source: '/volume1/blog',
                      skipped: true,
                      backups: [],
                    },
                  ]
                : [],
            ),
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ExternalAppBackups name="blog" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(
      await screen.findByText(/there is nothing to back up/),
    ).toBeInTheDocument()
    expect(screen.getByText('/volume1/blog -> /config')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('backs up every volume and reports each, even after one fails', async () => {
    const posted: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          posted.push(url)
          return Promise.resolve(
            url.includes('/volumes/db/')
              ? new Response('{"error":"busy"}', { status: 409 })
              : new Response('{}', { status: 202 }),
          )
        }
        const volumes = ['db', 'files'].map((name) => ({
          name,
          container: 'blog',
          path: `/${name}`,
          backups: [],
        }))
        return Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('backup-targets')
                ? [{ id: 't1', name: 'nas' }]
                : volumes,
            ),
          ),
        )
      }),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ExternalAppBackups name="blog" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Back up all volumes' }),
    )
    expect(
      await screen.findByText('files: backup started.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/db: not started\. .*busy/)).toBeInTheDocument()
    expect(posted).toHaveLength(2)
  })
})
