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
