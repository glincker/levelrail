import type { ReactNode } from 'react'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DigitalOceanHubPage } from './DigitalOceanHubPage'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({
    children,
    actions,
  }: {
    children?: ReactNode
    actions?: ReactNode
  }) => (
    <div>
      {actions}
      {children}
    </div>
  ),
}))
vi.mock('@/queries/cloudflareGrants', async (orig) => ({
  ...(await orig<typeof import('@/queries/cloudflareGrants')>()),
  useGrantsMe: () => ({ data: { root: true } }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const help = { token_url: 'https://cloud.digitalocean.com/', scope: 'read' }
const json = (body: unknown) => new Response(JSON.stringify(body))
const check = {
  status: 'active',
  valid: true,
  account_readable: true,
  readable_kinds: [],
  missing_kinds: [],
  not_readable_kinds: [],
  counts: {
    droplets: 3,
    domains: 2,
    volumes: 1,
    firewalls: 4,
    load_balancers: 0,
    kubernetes_clusters: 5,
  },
  checked_at: '2026-12-14T10:00:00Z',
}

function stub(state: { connected: boolean }, puts: string[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      await Promise.resolve()
      if (url.startsWith('/api/v1/digitalocean/inventory'))
        return json({
          kind: 'droplets',
          items: [],
          total: 0,
          limit: 25,
          offset: 0,
        })
      if (init?.method === 'PUT') {
        puts.push(typeof init.body === 'string' ? init.body : '')
        state.connected = true
      }
      return json({
        connected: state.connected,
        help,
        ...(state.connected ? { check } : {}),
      })
    }),
  )
}

describe('DigitalOceanHubPage', () => {
  it('sends the token once and clears the input afterwards', async () => {
    const puts: string[] = []
    stub({ connected: false }, puts)
    renderWithQueryI18n(<DigitalOceanHubPage />)
    const input = await screen.findByLabelText<HTMLInputElement>('API token')
    expect(input.type).toBe('password')
    fireEvent.change(input, { target: { value: 'secret-token' } })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(JSON.parse(puts[0] ?? '{}')).toEqual({
      token: 'secret-token',
      allow_narrower: false,
    })
    expect(await screen.findByRole('button', { name: 'Recheck' })).toBeTruthy()
    expect(document.body.textContent).not.toContain('secret-token')
  })

  it('shows one counter card per kind when connected', async () => {
    stub({ connected: true })
    renderWithQueryI18n(<DigitalOceanHubPage />)
    const list = await screen.findByRole('list', { name: 'Resource kinds' })
    expect(list.querySelectorAll('section')).toHaveLength(6)
    expect(list.textContent).toContain('Kubernetes')
    expect(list.textContent).toContain('5')
    expect(screen.getByText(/Spaces needs Spaces keys/)).toBeTruthy()
  })
})
