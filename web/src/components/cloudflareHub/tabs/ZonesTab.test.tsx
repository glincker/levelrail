import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import ZonesTab from './ZonesTab'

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

const zone = {
  id: 'z1',
  name: 'example.com',
  status: 'active',
  plan: 'Free',
  nameservers: ['a.ns.cloudflare.com'],
  settings: { ssl: 'full', development_mode: 'off' },
}

describe('ZonesTab', () => {
  it('previews a critical ssl change before applying it', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PATCH') {
          const body = JSON.parse(init.body as string) as { dry_run: boolean }
          calls.push(`patch:${body.dry_run}`)
          return Promise.resolve(
            json({
              plan: {
                resource: 'zone_settings',
                id: 'z1',
                action: 'update',
                before: {},
                after: {},
                diff: [{ field: 'ssl', before: 'full', after: 'strict' }],
                critical: true,
                reason: 'SSL change may break HTTPS',
              },
              dry_run: body.dry_run,
              applied: !body.dry_run,
            }),
          )
        }
        return Promise.resolve(
          json(_url.includes('/inventory') ? { items: [] } : { zones: [zone] }),
        )
      }),
    )
    renderWithQueryI18n(<ZonesTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('example.com'))
    fireEvent.click(await screen.findByLabelText('Strict'))
    expect(await screen.findByText('SSL change may break HTTPS')).toBeTruthy()
    expect(calls).toEqual(['patch:true'])
    fireEvent.click(screen.getByText('I understand, apply'))
    await vi.waitFor(() => expect(calls).toEqual(['patch:true', 'patch:false']))
  })

  it('hides settings the token cannot read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          json(url.includes('/inventory') ? { items: [] } : { zones: [zone] }),
        ),
      ),
    )
    renderWithQueryI18n(<ZonesTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('example.com'))
    expect(await screen.findByText('Development mode')).toBeTruthy()
    expect(screen.queryByText('Cache level')).toBeNull()
  })
})
