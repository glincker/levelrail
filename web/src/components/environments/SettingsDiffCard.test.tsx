import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SettingsDiffCard } from './SettingsDiffCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

const diff = (allowed: boolean) => ({
  a: { id: 'a', name: 'staging' },
  b: { id: 'b', name: 'qa' },
  look: 1,
  apps: [
    {
      key: 'web',
      app_a: 'web-staging',
      app_b: 'web-qa',
      status: 'paired',
      items: [{ field: 'health', group: 'look', a: 'readiness', b: '' }],
      health_copy: {
        source_app: 'web-staging',
        target_app: 'web-qa',
        allowed,
        reason_code: allowed ? undefined : 'protected_environment',
        before: null,
        after: { readiness: { path: '/up' } },
        target_revision: 'rev1',
        plan: 'rev1-rev2',
        port_differs: false,
      },
    },
  ],
})

function show(allowed: boolean) {
  const fetchMock = vi
    .fn()
    .mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify(diff(allowed)), { status: 200 }),
      ),
    )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SettingsDiffCard projectId="p" a="a" b="b" />
    </QueryClientProvider>,
  )
  return fetchMock
}

describe('SettingsDiffCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('writes the shown health check only after confirming', async () => {
    const fetchMock = show(true)
    await userEvent.click(await screen.findByRole('button', { name: 'copy' }))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await userEvent.click(
      screen.getByRole('button', { name: 'dialog.confirm' }),
    )
    await waitFor(() => expect(fetchMock.mock.calls.length).toBeGreaterThan(1))
    const [url, init] = fetchMock.mock.calls[1] as [string, RequestInit]
    expect(url).toBe('/api/v1/apps/web-qa/health')
    expect(init.headers).toMatchObject({ 'If-Match': '"rev1"' })
  })

  it('offers no copy onto a protected target', async () => {
    show(false)
    expect(await screen.findByText(/refused\./)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'copy' })).toBeNull()
  })
})
