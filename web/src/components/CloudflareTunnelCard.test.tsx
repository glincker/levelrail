import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CloudflareTunnelCard } from './CloudflareTunnelCard'
import type { CloudflareTunnelSettings } from '../queries/cloudflareTunnel'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

const fresh: CloudflareTunnelSettings = {
  enabled: false,
  has_token: false,
  status: 'disconnected',
}

function renderCard(settings: CloudflareTunnelSettings) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const body = url.endsWith('/logs')
      ? { available: true, logs: 'INF Registered tunnel connection' }
      : { ...settings, method: init?.method }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <CloudflareTunnelCard settings={settings} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CloudflareTunnelCard', () => {
  it('enables the tunnel on the first save of a pasted token', async () => {
    const user = userEvent.setup()
    const fetchMock = renderCard(fresh)

    await user.type(await screen.findByLabelText('Tunnel token'), 'tok')
    await user.click(screen.getByRole('button', { name: 'Connect' }))

    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(fetchMock.mock.calls[0]?.[1]?.body).toBe(
      JSON.stringify({ enabled: true, token: 'tok' }),
    )
  })

  it('asks for a route instead of claiming healthy', async () => {
    renderCard({ enabled: true, has_token: true, status: 'connected' })

    expect(
      await screen.findByRole('link', { name: 'Add a route' }),
    ).toHaveAttribute('href', expect.stringContaining('dash.cloudflare.com'))
    expect(screen.queryByText('Healthy')).not.toBeInTheDocument()
  })

  it('asks before disconnecting', async () => {
    const user = userEvent.setup()
    const fetchMock = renderCard({
      enabled: true,
      has_token: true,
      status: 'connected',
    })

    await user.click(
      await screen.findByRole('button', { name: 'Token and settings' }),
    )
    await user.click(await screen.findByRole('button', { name: 'Disconnect' }))
    const deleted = () =>
      fetchMock.mock.calls.filter((c) => c[1]?.method === 'DELETE')
    expect(deleted()).toHaveLength(0)
    const buttons = await screen.findAllByRole('button', {
      name: 'Disconnect',
    })
    await user.click(buttons[buttons.length - 1] as HTMLElement)

    await waitFor(() => expect(deleted()).toHaveLength(1))
  })

  it('shows the error reason and connector logs on request', async () => {
    const user = userEvent.setup()
    renderCard({
      enabled: true,
      has_token: true,
      status: 'error',
      message: 'cloudflared keeps exiting',
    })

    expect(
      await screen.findByText('cloudflared keeps exiting'),
    ).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'Show connector logs' }),
    )

    expect(await screen.findByRole('log')).toHaveTextContent(
      'Registered tunnel connection',
    )
  })
})
