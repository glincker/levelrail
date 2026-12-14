import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import CertificatesTab from './CertificatesTab'

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}
const ZONE = 'a'.repeat(32)
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const list = (source = 'ok') => ({
  zones: [
    {
      zone_id: ZONE,
      zone: 'example.com',
      ssl_mode: 'full',
      edge: [
        {
          id: 'e1',
          type: 'universal',
          hosts: ['example.com'],
          status: 'active',
          authority: 'Let’s Encrypt',
          expires_at: '2099-01-01T00:00:00Z',
        },
      ],
      origin: [
        {
          id: 'cfoc_1',
          hosts: ['example.com'],
          key_type: 'ecc',
          expires_at: '2020-01-01T00:00:00Z',
          installed: [{ app: 'web', domain: 'example.com' }],
          levelrail_managed: true,
        },
      ],
    },
  ],
  sources: { cloudflare: source },
})

type Handler = (url: string, init?: RequestInit) => Response | undefined
function stub(extra: Handler, me: unknown = { root: true, effective: [] }) {
  const calls: { m: string; url: string; body?: Record<string, unknown> }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        m: init?.method ?? 'GET',
        url,
        body: init?.body
          ? (JSON.parse(init.body as string) as Record<string, unknown>)
          : undefined,
      })
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.includes('/settings/runtime'))
        return Promise.resolve(json({ settings: [], restart: {} }))
      if (url.includes('/grants/me')) return Promise.resolve(json(me))
      if (url.includes('/certificates')) return Promise.resolve(json(list()))
      if (url.includes('/dns')) return Promise.resolve(json({ items: [] }))
      if (url.includes('/domains'))
        return Promise.resolve(
          json([
            {
              domain: 'example.com',
              service_name: 'web',
              waf_enabled: false,
              has_redirect: false,
              maintenance_enabled: false,
              has_basic_auth: false,
            },
          ]),
        )
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

describe('CertificatesTab', () => {
  it('lists certificates and notes a degraded source', async () => {
    stub((url) =>
      url.endsWith('/certificates') ? json(list('unavailable')) : undefined,
    )
    renderWithQueryI18n(<CertificatesTab hub={hub} canWrite />)
    expect(
      await screen.findByRole('heading', { name: 'example.com' }),
    ).toBeTruthy()
    expect(screen.getByText(/unavailable right now/)).toBeTruthy()
    expect(screen.getByText('Expired')).toBeTruthy()
    expect(screen.getByText('Levelrail managed')).toBeTruthy()
  })

  it('hides Issue for a non-root caller', async () => {
    stub(() => undefined, { root: false, effective: [] })
    renderWithQueryI18n(<CertificatesTab hub={hub} canWrite />)
    const btn = await screen.findByText('Issue certificate')
    await waitFor(() =>
      expect((btn.closest('button') as HTMLButtonElement).disabled).toBe(true),
    )
    expect(screen.getByText('Needs root access')).toBeTruthy()
  })

  it('previews an issue then applies, install required', async () => {
    const calls = stub((url, init) => {
      if (init?.method !== 'POST' || !url.endsWith('/certificates/origin'))
        return undefined
      const b = JSON.parse(init.body as string) as { dry_run: boolean }
      return b.dry_run
        ? json({
            plan: {
              issue: {
                hosts: ['example.com'],
                validity_days: 90,
                key_type: 'ecc',
              },
              install: {
                app: 'web',
                domain: 'example.com',
                replaces: { id: 'x' },
              },
            },
            critical: false,
          })
        : json({
            certificate: { id: 'cfoc_2', hosts: [], expires_at: '' },
            installed: null,
          })
    })
    renderWithQueryI18n(<CertificatesTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Issue certificate'))
    const preview = await screen.findByText('Preview changes')
    expect((preview.closest('button') as HTMLButtonElement).disabled).toBe(true)
    const select = await screen.findByRole('combobox')
    await screen.findByRole('option', { name: 'web/example.com' })
    fireEvent.change(select, { target: { value: 'web/example.com' } })
    fireEvent.click(preview)
    expect(await screen.findByText(/replaces the certificate/)).toBeTruthy()
    fireEvent.click(screen.getByText('Issue and install'))
    await waitFor(() =>
      expect(
        calls.filter((c) => c.m === 'POST' && c.body?.dry_run === false),
      ).toHaveLength(1),
    )
  })

  it('offers force when a certificate is in use', async () => {
    const calls = stub((url, init) => {
      if (init?.method !== 'DELETE') return undefined
      return url.includes('force=true')
        ? json(null, 200)
        : json(
            {
              error: 'cert_in_use',
              message: 'in use',
              installed: [{ app: 'web', domain: 'example.com' }],
            },
            409,
          )
    })
    renderWithQueryI18n(<CertificatesTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Revoke'))
    fireEvent.click(await screen.findByText('Preview changes'))
    expect(
      await screen.findByText('This certificate is installed on apps.'),
    ).toBeTruthy()
    fireEvent.click(screen.getByRole('switch'))
    fireEvent.click(screen.getByText('Preview changes'))
    await waitFor(() =>
      expect(
        calls.some((c) => c.m === 'DELETE' && c.url.includes('force=true')),
      ).toBe(true),
    )
  })

  it('asks for force when strict is not ready', async () => {
    const calls = stub((_url, init) => {
      if (init?.method !== 'PUT') return undefined
      const b = JSON.parse(init.body as string) as {
        dry_run: boolean
        force: boolean
      }
      if (b.dry_run)
        return json({
          zone_id: ZONE,
          from: 'full',
          mode: 'strict',
          missing: ['api.example.com'],
          critical: true,
          dry_run: true,
        })
      return b.force
        ? json({ zone_id: ZONE, mode: 'strict' })
        : json(
            {
              error: 'origin_not_ready',
              message: 'no',
              missing: ['api.example.com'],
            },
            409,
          )
    })
    renderWithQueryI18n(<CertificatesTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByRole('radio', { name: 'Strict' }))
    expect(await screen.findByText('api.example.com')).toBeTruthy()
    const apply = screen
      .getByText('Apply')
      .closest('button') as HTMLButtonElement
    expect(apply.disabled).toBe(true)
    fireEvent.click(screen.getByRole('switch'))
    fireEvent.click(apply)
    await waitFor(() =>
      expect(
        calls.some(
          (c) =>
            c.m === 'PUT' &&
            c.body?.force === true &&
            c.body?.dry_run === false,
        ),
      ).toBe(true),
    )
  })
})
