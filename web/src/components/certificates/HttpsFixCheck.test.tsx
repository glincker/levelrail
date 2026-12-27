import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HttpsFixCheck } from './HttpsFixCheck'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

const api = 'POST /api/v1/dns/zones/example.com/records?provider=cloudflare'
const body = { name: '@', type: 'CAA' }

const check = {
  domain: 'www.example.com',
  checked_at: '2026-01-01T00:00:00Z',
  status: 'error',
  findings: [
    {
      id: 'caa',
      severity: 'error',
      title: 'CAA records block',
      message: 'add the record',
      fix: {
        id: 'add_caa_record_hint',
        label: 'Add the CAA record',
        record: 'example.com CAA 0 issue "letsencrypt.org"',
        api,
        body,
      },
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('HttpsFixCheck', () => {
  it('shows the write and sends it only after confirming', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify(check))),
    )
    vi.stubGlobal('fetch', fetchMock)
    const writes = () => fetchMock.mock.calls.filter(([, init]) => init?.method)
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HttpsFixCheck domain="www.example.com" />
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button', { name: /httpsFix\.title/ }))
    await user.click(
      await screen.findByRole('button', { name: /add the caa record/i }),
    )
    expect(screen.getByRole('dialog')).toHaveTextContent('letsencrypt.org')
    expect(writes()).toHaveLength(0)

    await user.click(screen.getByRole('button', { name: /httpsFix\.apply/ }))
    expect(writes()).toHaveLength(1)
    expect(writes()[0]?.[0]).toBe(api.split(' ')[1])
    expect(writes()[0]?.[1]?.body).toBe(JSON.stringify(body))
  })

  it('names the zone and hosts, and asks for step-up instead of failing', async () => {
    const strict = {
      ...check,
      findings: [
        {
          id: 'proxy',
          severity: 'warn',
          title: 'Proxied',
          message: 'set strict',
          fix: {
            id: 'switch_proxy_mode_hint',
            label: 'Set Full (strict)',
            api: 'PUT /api/v1/cloudflare/zones/z1/security',
            body: { ssl: 'strict' },
            zone: 'example.com',
            hosts: ['www.example.com', 'api.example.com'],
          },
        },
      ],
    }
    const fetchMock = vi.fn<typeof fetch>((url, init) => {
      if (init?.method === 'PUT')
        return Promise.resolve(
          new Response(
            JSON.stringify({
              error: 'step_up_required',
              code: 'step_up_required',
            }),
            { status: 403 },
          ),
        )
      const body = url === '/api/v1/auth/step-up' ? { methods: [] } : strict
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HttpsFixCheck domain="www.example.com" />
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: /httpsFix\.title/ }))
    await user.click(
      await screen.findByRole('button', { name: /set full \(strict\)/i }),
    )
    const confirm = screen.getByRole('dialog')
    expect(confirm).toHaveTextContent('httpsFix.wholeZone')
    expect(confirm).toHaveTextContent('api.example.com')

    await user.click(screen.getByRole('button', { name: /httpsFix\.apply/ }))
    expect(
      await screen.findByRole('dialog', { name: /stepUp\.title/ }),
    ).toBeInTheDocument()
    expect(screen.queryByText('step_up_required')).not.toBeInTheDocument()
  })

  it('offers to connect the DNS account when no write is possible', async () => {
    const manual = {
      ...check,
      findings: [
        {
          ...check.findings[0],
          fix: { ...check.findings[0]?.fix, api: undefined, body: undefined },
        },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>((url) => {
        const at = url instanceof Request ? url.url : url.toString()
        const reply = at.includes('/dns-provider')
          ? { provider: 'cloudflare', connected: false }
          : manual
        return Promise.resolve(new Response(JSON.stringify(reply)))
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <HttpsFixCheck domain="www.example.com" />
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('button', { name: /httpsFix\.title/ }))
    expect(
      await screen.findByRole('button', { name: /connectAction/ }),
    ).toBeInTheDocument()
  })
})
