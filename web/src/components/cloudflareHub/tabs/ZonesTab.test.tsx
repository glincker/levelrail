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

const plan = {
  resource: 'zone_settings',
  id: 'z1',
  action: 'update',
  before: {},
  after: {},
  diff: [{ field: 'ssl', before: 'full', after: 'strict' }],
  critical: true,
  reason: 'SSL change may break HTTPS',
}

// Serves the zone list, the dry run, and a scripted answer for the real PATCH.
function stubZones(real: () => Response, calls: string[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/api/v1/auth/step-up') && !init?.method) {
        return Promise.resolve(json({ methods: ['password'] }))
      }
      if (url.endsWith('/api/v1/auth/step-up')) {
        const body = JSON.parse(init?.body as string) as { action: string }
        calls.push(`grant:${body.action}`)
        return Promise.resolve(json({ action: body.action }))
      }
      if (init?.method === 'PATCH') {
        const body = JSON.parse(init.body as string) as { dry_run: boolean }
        calls.push(`patch:${body.dry_run}`)
        return Promise.resolve(
          body.dry_run ? json({ plan, dry_run: true, applied: false }) : real(),
        )
      }
      return Promise.resolve(
        json(url.includes('/inventory') ? { items: [] } : { zones: [zone] }),
      )
    }),
  )
}

async function applyStrict() {
  renderWithQueryI18n(<ZonesTab hub={hub} canWrite />)
  fireEvent.click(await screen.findByText('example.com'))
  fireEvent.click(await screen.findByLabelText('Strict'))
  await screen.findByText('SSL change may break HTTPS')
  fireEvent.click(screen.getByText('I understand, apply'))
}

describe('ZonesTab step-up', () => {
  it('asks for a grant on step_up_required, then retries the patch', async () => {
    const calls: string[] = []
    let attempt = 0
    stubZones(() => {
      attempt += 1
      return attempt === 1
        ? json(
            {
              error: 'step_up_required',
              code: 'step_up_required',
              action: 'hub_critical',
              provider: 'cloudflare',
              reason: 'SSL change may break HTTPS',
            },
            403,
          )
        : json({ plan, dry_run: false, applied: true })
    }, calls)
    await applyStrict()
    fireEvent.change(await screen.findByLabelText('Password'), {
      target: { value: 'pw' },
    })
    fireEvent.click(screen.getByText('Confirm'))
    await vi.waitFor(() =>
      expect(calls).toEqual([
        'patch:true',
        'patch:false',
        'grant:hub_critical',
        'patch:false',
      ]),
    )
  })

  it('shows a clear message when step-up is unavailable', async () => {
    stubZones(
      () =>
        json(
          { error: 'step_up_unavailable', code: 'step_up_unavailable' },
          403,
        ),
      [],
    )
    await applyStrict()
    expect(await screen.findByText(/Enroll an authenticator app/)).toBeTruthy()
  })
})
