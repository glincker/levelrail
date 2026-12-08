import { renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  tunnelPollInterval,
  tunnelState,
  useCloudflareTunnelStatus,
} from './cloudflareTunnel'
import { createTestQueryClient } from '@/test/testQueryClient'

function wrapper({ children }: { children: ReactNode }) {
  const client = createTestQueryClient()
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useCloudflareTunnelStatus', () => {
  it('sends no request while the feature is off', () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    renderHook(() => useCloudflareTunnelStatus(false), { wrapper })
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('fetches the tunnel settings once the feature is on', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ enabled: false, status: 'disabled' }), {
          status: 200,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderHook(() => useCloudflareTunnelStatus(true), { wrapper })
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
  })
})

describe('tunnel state and polling', () => {
  it('maps the wire status to what the operator sees', () => {
    expect(tunnelState({ enabled: false, status: 'connected' })).toBe('off')
    expect(tunnelState({ enabled: true, status: 'disconnected' })).toBe(
      'connecting',
    )
    expect(tunnelState({ enabled: true, status: 'error' })).toBe('error')
  })

  it('polls faster while connecting and not at all when off', () => {
    const base = { has_token: true, enabled: true } as const
    const fast = tunnelPollInterval({ ...base, status: 'connecting' })
    const slow = tunnelPollInterval({ ...base, status: 'connected' })
    expect(Number(fast)).toBeLessThan(Number(slow))
    expect(
      tunnelPollInterval({ ...base, enabled: false, status: 'disconnected' }),
    ).toBe(false)
  })
})
