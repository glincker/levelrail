import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../test/allI18n'
import { WaitingDeployBanner } from './WaitingDeployBanner'
import { deployAttemptKeys } from '../queries/deployAttempts'
import type { DeployAttempt } from '../types/deployAttempt'

const held: DeployAttempt = {
  id: 'dep_9',
  service_name: 'web',
  image: 'web:2',
  status: 'held',
  started_at: '2026-01-01T00:00:00Z',
  waiting_for_node: { node: 'worker-b', expires_at: '2026-01-04T00:00:00Z' },
}

function renderBanner(attempts: DeployAttempt[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(deployAttemptKeys.list('web'), attempts)
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <WaitingDeployBanner appName="web" nodeOffline={false} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('WaitingDeployBanner', () => {
  it('names the server and cancels the waiting deploy', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            init?.method === 'POST' ? { ...held, status: 'canceled' } : [],
          ),
          { status: 200 },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderBanner([held])
    expect(screen.getByText('A deploy waits for node worker-b')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel deploy' }))
    const dialog = await screen.findByRole('dialog')
    const confirm = Array.from(dialog.querySelectorAll('button')).find(
      (b) => b.textContent === 'Cancel deploy',
    )
    expect(confirm).toBeDefined()
    if (confirm) fireEvent.click(confirm)
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/deploys/dep_9/cancel',
        expect.objectContaining({ method: 'POST' }),
      )
    })
  })

  it('shows nothing when no deploy waits', () => {
    renderBanner([
      { ...held, status: 'succeeded', waiting_for_node: undefined },
    ])
    expect(screen.queryByText(/A deploy waits/)).toBeNull()
  })
})
