import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import AppCloudflareCard from './AppCloudflareCard'

const root = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    to,
    search,
    className,
  }: {
    children: React.ReactNode
    to: string
    search?: Record<string, string>
    className?: string
  }) => (
    <a
      className={className}
      href={`${to}?${new URLSearchParams(search).toString()}`}
    >
      {children}
    </a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
const stub = (res: Response) =>
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(res.clone())),
  )

const host = {
  hostname: 'app.example.com',
  zone_id: 'z1',
  zone_name: 'example.com',
  proxied: true,
  records: [{ id: 'r1', type: 'CNAME', content: 't', proxied: true }],
  tunnel: { id: 't1', name: 'edge', status: 'healthy' },
  cache: { development_mode: false, last_purge_at: null },
  access_app: { id: 'a1', name: 'Admin' },
  cert: { kind: 'edge', expires_at: '2027-01-01T00:00:00Z', warn: true },
}

describe('AppCloudflareCard', () => {
  it('renders one row with chips that deep link into each tab', async () => {
    stub(
      json({
        connected: true,
        hostnames: [host],
        sources: { cloudflare: 'ok' },
      }),
    )
    renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    const dns = await screen.findByRole('link', { name: /CNAME record/ })
    expect(dns.getAttribute('href')).toContain('tab=dns')
    expect(dns.getAttribute('href')).toContain('zone=z1')
    expect(dns.getAttribute('href')).toContain('q=app.example.com')
    expect(
      screen.getByRole('link', { name: 'Tunnel edge' }).getAttribute('href'),
    ).toContain('tab=tunnels&id=t1')
    expect(
      screen.getByRole('link', { name: 'Cache' }).getAttribute('href'),
    ).toContain('tab=cache&zone=z1')
    expect(
      screen.getByRole('link', { name: 'Access Admin' }).getAttribute('href'),
    ).toContain('tab=access&id=a1')
    const cert = screen.getByRole('link', { name: 'Edge certificate' })
    expect(cert.getAttribute('href')).toContain('tab=certificates')
    expect(cert.className).toContain('text-tone-warning')
  })

  it('stays quiet when the app hostname is in no zone', async () => {
    stub(
      json({ connected: true, hostnames: [], sources: { cloudflare: 'ok' } }),
    )
    const { container } = renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    await new Promise((r) => setTimeout(r, 30))
    expect(screen.queryByRole('link')).toBeNull()
    expect(container.textContent).toBe('')
  })

  it('offers a connect link to root only when not connected', async () => {
    stub(
      json({
        connected: false,
        hostnames: [],
        sources: { cloudflare: 'not_connected' },
      }),
    )
    const { unmount } = renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    expect(await screen.findByRole('link', { name: 'Connect' })).toBeTruthy()
    unmount()
    root.value = false
    const { container } = renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    await new Promise((r) => setTimeout(r, 30))
    expect(container.textContent).toBe('')
    root.value = true
  })

  it('hides on 404 and 501', async () => {
    stub(json({ error: 'nope' }, 501))
    const { container } = renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    await new Promise((r) => setTimeout(r, 30))
    expect(container.textContent).toBe('')
  })

  it('shows a retry when the links fail to load', async () => {
    stub(json({ error: 'boom' }, 500))
    renderWithQueryI18n(<AppCloudflareCard appId="web" />)
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})
