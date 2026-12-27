import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { ExternalAppsCard } from './ExternalAppsCard'

const root = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...rest }: { children?: ReactNode; to: string }) => (
    <a {...rest} href={to}>
      {children}
    </a>
  ),
}))

function show() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('[]'))),
  )
  return render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <ExternalAppsCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('ExternalAppsCard with none yet', () => {
  afterEach(() => {
    root.value = true
    vi.unstubAllGlobals()
  })

  it('offers root a link to find what already runs', async () => {
    show()
    expect(
      await screen.findByRole('link', {
        name: 'Find what already runs on this server',
      }),
    ).toHaveAttribute('href', '/migrate')
  })

  it('renders nothing for others', () => {
    root.value = false
    expect(show().container).toBeEmptyDOMElement()
  })
})

describe('ExternalAppsCard backup age', () => {
  afterEach(() => vi.unstubAllGlobals())

  it.each([
    ['never backed up', 200, 'Never backed up'],
    ['unknown on error', 500, 'Backup state unknown'],
  ])('%s', async (_, status, label) => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.includes('/volumes')
            ? new Response(
                JSON.stringify([
                  { name: 'db', container: 'c', path: '/d', backups: [] },
                ]),
                { status },
              )
            : new Response(
                JSON.stringify([
                  { name: 'blog', status: 'running', running: 1 },
                ]),
              ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ExternalAppsCard />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(await screen.findByText(label)).toBeInTheDocument()
  })
})
