import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import { SyncStrip } from '../SyncStrip'
import DriftTab from './DriftTab'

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

const item = {
  kind: 'dns_records',
  cf_id: 'r1',
  zone_id: 'z1',
  name: 'www.example.com',
  managed_by: 'levelrail',
  last_synced_at: '2026-12-13T10:00:00Z',
  drift_state: 'changed',
  diff: [{ field: 'content', before: '1.1.1.1', after: '2.2.2.2' }],
}

describe('DriftTab', () => {
  it('previews a revert, needs the critical confirm, then applies', async () => {
    const posts: boolean[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          const body = JSON.parse(init.body as string) as { dry_run: boolean }
          posts.push(body.dry_run)
          return Promise.resolve(
            json({
              plan: {
                resource: 'dns_records',
                id: 'r1',
                action: 'update',
                before: {},
                after: {},
                diff: [
                  { field: 'content', before: '2.2.2.2', after: '1.1.1.1' },
                ],
                critical: true,
                reason: 'Record serves live traffic',
              },
              dry_run: body.dry_run,
              applied: !body.dry_run,
            }),
          )
        }
        return Promise.resolve(json({ items: [item] }))
      }),
    )
    renderWithQueryI18n(<DriftTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Revert'))
    expect(await screen.findByText('Record serves live traffic')).toBeTruthy()
    expect(posts).toEqual([true])
    const confirm = screen.getAllByText('Revert').at(-1)?.closest('button')
    expect(confirm?.disabled).toBe(true)
    fireEvent.click(screen.getByRole('checkbox'))
    fireEvent.click(confirm as HTMLElement)
    await vi.waitFor(() => expect(posts).toEqual([true, false]))
  })

  it('shows the empty state when nothing drifted', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ items: [] }))),
    )
    renderWithQueryI18n(<DriftTab hub={hub} canWrite />)
    expect(await screen.findByText('No drift')).toBeTruthy()
  })
})

describe('SyncStrip', () => {
  it('shows the last sync and starts a sync', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          posts.push('sync')
          return Promise.resolve(json({ run_id: 'x', kinds: [] }, 202))
        }
        return Promise.resolve(
          json({ last_synced_at: new Date().toISOString(), runs: [] }),
        )
      }),
    )
    renderWithQueryI18n(<SyncStrip canWrite />)
    expect(await screen.findByText(/Last synced/)).toBeTruthy()
    fireEvent.click(screen.getByText('Sync now'))
    await vi.waitFor(() => expect(posts).toEqual(['sync']))
  })
})

describe('DriftTab step-up', () => {
  const plan = {
    resource: 'dns_records',
    id: 'r1',
    action: 'update',
    before: {},
    after: {},
    diff: [{ field: 'content', before: '2.2.2.2', after: '1.1.1.1' }],
    critical: true,
    reason: 'Record serves live traffic',
  }

  function stubDrift(calls: string[], refuseWith: unknown) {
    let refused = false
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/api/v1/auth/step-up') && !init?.method) {
          return Promise.resolve(json({ methods: ['password'] }))
        }
        if (url.endsWith('/api/v1/auth/step-up')) {
          calls.push('grant')
          return Promise.resolve(json({ action: 'hub_critical' }))
        }
        if (init?.method === 'POST') {
          const body = JSON.parse(init.body as string) as { dry_run: boolean }
          calls.push(`revert:${body.dry_run}`)
          if (body.dry_run) {
            return Promise.resolve(
              json({ plan, dry_run: true, applied: false }),
            )
          }
          if (!refused) {
            refused = true
            return Promise.resolve(json(refuseWith, 403))
          }
          return Promise.resolve(json({ plan, dry_run: false, applied: true }))
        }
        return Promise.resolve(json({ items: [item] }))
      }),
    )
  }

  async function applyRevert() {
    renderWithQueryI18n(<DriftTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Revert'))
    await screen.findByText('Record serves live traffic')
    fireEvent.click(screen.getByRole('checkbox'))
    fireEvent.click(screen.getAllByText('Revert').at(-1) as HTMLElement)
  }

  it('grants step-up on step_up_required, then retries the revert', async () => {
    const calls: string[] = []
    stubDrift(calls, {
      error: 'step_up_required',
      code: 'step_up_required',
      action: 'hub_critical',
      provider: 'cloudflare',
    })
    await applyRevert()
    fireEvent.change(await screen.findByLabelText('Password'), {
      target: { value: 'pw' },
    })
    fireEvent.click(screen.getByText('Confirm'))
    await vi.waitFor(() =>
      expect(calls).toEqual([
        'revert:true',
        'revert:false',
        'grant',
        'revert:false',
      ]),
    )
  })

  it('shows a clear message when the account has no TOTP', async () => {
    stubDrift([], {
      error: 'step_up_unavailable',
      code: 'step_up_unavailable',
    })
    await applyRevert()
    expect(await screen.findByText(/Enroll an authenticator app/)).toBeTruthy()
  })
})
