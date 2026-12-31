import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Suspense, type ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../test/NewSurfacesProviders'
import { jsonResponse } from '../test/newSurfacesI18n'
import { DatabaseSlowQueriesPanel } from './DatabaseSlowQueriesPanel'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    search,
  }: {
    children: ReactNode
    to: string
    search?: { sql?: string }
  }) => (
    <a href={to} data-sql={search?.sql}>
      {children}
    </a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

describe('DatabaseSlowQueriesPanel', () => {
  it('links each row to the console and offers a grouped view', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.includes('group=true'))
        return Promise.resolve(
          jsonResponse({
            groups: [{ query: 'select ?', count: 3, total_ms: 30, max_ms: 20 }],
            total: 1,
          }),
        )
      if (input.includes('/slow-queries'))
        return Promise.resolve(
          jsonResponse({
            entries: [
              {
                timestamp: '2026-11-01T00:00:00Z',
                duration_ms: 20,
                query: 'select 1',
              },
            ],
            total: 1,
          }),
        )
      return Promise.resolve(
        jsonResponse({ name: 'orders', engine: 'postgres' }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <NewSurfacesProviders>
        <Suspense>
          <DatabaseSlowQueriesPanel databaseName="orders" />
        </Suspense>
      </NewSurfacesProviders>,
    )
    const links = await screen.findAllByRole('link', {
      name: 'Open in query console',
    })
    expect(links[0]).toHaveAttribute('data-sql', 'select 1')
    await userEvent.click(screen.getByRole('button', { name: 'Grouped' }))
    expect((await screen.findAllByText('select ?')).length).toBeGreaterThan(0)
  })

  it('offers a retry when the list fails to load', async () => {
    let fail = true
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) => {
        if (!input.includes('/slow-queries'))
          return Promise.resolve(
            jsonResponse({ name: 'orders', engine: 'postgres' }),
          )
        if (fail)
          return Promise.resolve(jsonResponse({ error: 'log unreadable' }, 500))
        return Promise.resolve(jsonResponse({ entries: [], total: 0 }))
      }),
    )
    render(
      <NewSurfacesProviders>
        <Suspense>
          <DatabaseSlowQueriesPanel databaseName="orders" />
        </Suspense>
      </NewSurfacesProviders>,
    )
    const retry = await screen.findByRole(
      'button',
      { name: /try again|retry/i },
      { timeout: 5000 },
    )
    fail = false
    await userEvent.click(retry)
    expect(
      await screen.findByText('No slow queries in range'),
    ).toBeInTheDocument()
  })
})
