import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { Suspense } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { MissedLogs } from './MissedLogs'

const plan = {
  app_name: 'web',
  host: 'logs.example.com',
  holes: [],
  lines: 3,
  max_lines: 100,
  plan_id: 'p1',
}

describe('MissedLogs', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows the hole and sends with the plan it showed', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/missed')
              ? plan
              : { state: init?.method ? 'running' : 'idle', sent: 0, total: 3 },
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Suspense fallback={null}>
          <MissedLogs appName="web" />
        </Suspense>
      </QueryClientProvider>,
    )

    fireEvent.click(await screen.findByRole('button', { name: 'Send them' }))

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/log-drain/resend',
        expect.objectContaining({ body: '{"plan_id":"p1"}' }),
      ),
    )
  })
})
