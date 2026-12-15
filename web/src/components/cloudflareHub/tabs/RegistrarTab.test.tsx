import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import RegistrarTab from './RegistrarTab'

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const domain = {
  name: 'example.com',
  zone_id: 'z1',
  expires_at: '2099-01-01T00:00:00Z',
  auto_renew: true,
  locked: true,
  privacy: true,
  status: 'active',
}

type Call = { m: string; url: string; body?: Record<string, unknown> }

function stub(
  extra: (url: string, init?: RequestInit) => Response | undefined,
) {
  const calls: Call[] = []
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
      if (url.endsWith('/registrar/domains'))
        return Promise.resolve(json({ domains: [domain] }))
      if (url.includes('settings'))
        return Promise.resolve(json({ settings: [] }))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

describe('RegistrarTab', () => {
  it('lists a domain with its beta badge and toggles', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<RegistrarTab hub={hub} canWrite />)
    expect(await screen.findByText('example.com')).toBeTruthy()
    expect(screen.getByText('Beta')).toBeTruthy()
    expect(screen.getByText('Privacy on')).toBeTruthy()
  })

  it.each([403, 404, 501])('stays quiet on %i', async (status) => {
    stub((url) =>
      url.endsWith('/registrar/domains')
        ? json({ error: 'nope' }, status)
        : undefined,
    )
    renderWithQueryI18n(<RegistrarTab hub={hub} canWrite />)
    expect(
      await screen.findByText(
        'The registrar is not available for this connection.',
      ),
    ).toBeTruthy()
  })

  it('previews with a dry run, then applies the change', async () => {
    const calls = stub((url, init) =>
      init?.method === 'PUT' && url.includes('/registrar/domains/')
        ? json({ critical: true, step_up: { required: false } })
        : undefined,
    )
    renderWithQueryI18n(<RegistrarTab hub={hub} canWrite />)
    await screen.findByText('example.com')
    fireEvent.click(screen.getByRole('switch', { name: 'Auto renew' }))
    await waitFor(() =>
      expect(calls.filter((c) => c.m === 'PUT')).toHaveLength(2),
    )
    const puts = calls.filter((c) => c.m === 'PUT')
    expect(puts.map((p) => p.body?.dry_run)).toEqual([true, false])
    expect(puts[1]?.body?.auto_renew).toBe(false)
  })

  it('opens step-up before the real update when the plan requires it', async () => {
    const calls = stub((url, init) =>
      init?.method === 'PUT' && url.includes('/registrar/domains/')
        ? json({
            critical: true,
            step_up: { required: true, reason: 'transfer lock' },
          })
        : undefined,
    )
    renderWithQueryI18n(<RegistrarTab hub={hub} canWrite />)
    await screen.findByText('example.com')
    fireEvent.click(screen.getByRole('switch', { name: 'Auto renew' }))
    expect(await screen.findByText(/transfer lock/)).toBeTruthy()
    expect(calls.filter((c) => c.m === 'PUT')).toHaveLength(1)
  })
})
