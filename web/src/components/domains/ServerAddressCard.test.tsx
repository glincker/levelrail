import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { ServerAddressDetails } from './ServerAddressCard'

function mockApi(installKind: string) {
  const bodies: Record<string, unknown> = {
    '/api/v1/system/server-address': {
      source: 'detected',
      ipv4: '203.0.113.10',
      detected: {},
      override: {},
      behind_nat: false,
      tls_terminated_upstream: false,
    },
    '/api/v1/auth/login-options': { install_kind: installKind },
    '/api/v1/system/proxy-integration': {
      ingress: {
        http_port: 18080,
        https_port: 18443,
        dashboard_addr: '0.0.0.0:18081',
      },
    },
  }
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(new Response(JSON.stringify(bodies[url]))),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function show() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ServerAddressDetails />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ServerAddressDetails override', () => {
  it('shows the detected value with a Change button', async () => {
    mockApi('container')
    show()
    await screen.findByText('203.0.113.10')
    expect(screen.getByRole('button', { name: 'Change' })).toBeInTheDocument()
  })
})

describe('ServerAddressDetails on a NAS', () => {
  it('names the listening ports and links to the tunnel flow', async () => {
    mockApi('synology')
    show()
    expect(await screen.findByText(/18080.*18443.*18081/)).toBeInTheDocument()
    expect(screen.getByText('Set up a tunnel').closest('a')).toHaveAttribute(
      'href',
      '/settings/cloudflare-tunnel',
    )
  })

  it('stays quiet on other hosts', async () => {
    const fetchMock = mockApi('container')
    show()
    await screen.findByText('203.0.113.10')
    expect(screen.queryByText(/belong to the NAS/)).not.toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalledWith(
      '/api/v1/system/proxy-integration',
      expect.anything(),
    )
  })
})
