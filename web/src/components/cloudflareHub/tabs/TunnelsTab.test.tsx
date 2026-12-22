import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import TunnelsTab from './TunnelsTab'

vi.mock('../../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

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

const tunnel = (over: Record<string, unknown> = {}) => ({
  id: 't1',
  name: 'edge-one',
  status: 'healthy',
  created_at: '2026-12-01T00:00:00Z',
  managed: true,
  connectors: [
    {
      id: 'c1',
      version: '2026.1',
      origin_ip: '203.0.113.1',
      arch: 'amd64',
      colo: 'FRA',
      opened_at: '2026-12-01T00:00:00Z',
    },
  ],
  hostnames: [
    {
      hostname: 'app.example.com',
      service: 'http://localhost:8080',
      zone_id: 'z1',
      cname_ok: true,
    },
  ],
  ...over,
})

type Handler = (url: string, init?: RequestInit) => Response | undefined

function stub(extra: Handler, items: unknown[] = [tunnel()]) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.endsWith('/tunnels'))
        return Promise.resolve(json({ tunnels: items }))
      if (url.includes('/status')) {
        return Promise.resolve(
          json({ status: 'healthy', connectors: [], checked_at: 'x' }),
        )
      }
      return Promise.resolve(json({ zones: [] }))
    }),
  )
  return calls
}

describe('TunnelsTab', () => {
  it('lists tunnels with status word, colo chips and hostnames', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    expect(await screen.findByText('edge-one')).toBeTruthy()
    expect(screen.getByText('Healthy')).toBeTruthy()
    expect(screen.getByText('FRA')).toBeTruthy()
    expect(screen.getByText('app.example.com')).toBeTruthy()
  })

  it('shows the run snippet once after create and clears it on close', async () => {
    stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/tunnels')
        ? json(
            {
              tunnel: tunnel({ id: 't2', name: 'new-one' }),
              run: {
                docker: 'docker run cloudflared --token SECRET',
                systemd: 'systemd SECRET',
                levelrail: 'levelrail SECRET',
                shown_once: true,
              },
            },
            201,
          )
        : undefined,
    )
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add tunnel'))
    fireEvent.click(await screen.findByText('Create'))
    expect(await screen.findByText(/Shown once/)).toBeTruthy()
    expect(screen.queryByText(/levelrail SECRET/)).toBeNull()
    fireEvent.click(screen.getByRole('tab', { name: 'Another machine' }))
    fireEvent.click(await screen.findByRole('tab', { name: 'Docker' }))
    fireEvent.click(await screen.findByText('Reveal'))
    expect(document.body.textContent).toContain('run --token SECRET')
    fireEvent.click(screen.getByText('Done'))
    await waitFor(() =>
      expect(screen.queryByRole('tab', { name: 'Another machine' })).toBeNull(),
    )
  })

  it('runs a tunnel on this server and confirms a replacement', async () => {
    const bodies: string[] = []
    stub((url, init) => {
      if (url.endsWith('/t1/run'))
        return json({
          run: { docker: 'd', systemd: 's', levelrail: 'l' },
        })
      if (!url.endsWith('/local-connector')) return undefined
      bodies.push(init?.body as string)
      return bodies.length === 1
        ? json({ error: 'connector_in_use', message: 'in use' }, 409)
        : json({ tunnel_id: 't1', enabled: true })
    })
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Run command'))
    fireEvent.click(await screen.findByText('Run on this server'))
    fireEvent.click(await screen.findByText('Replace tunnel'))
    expect(await screen.findByText(/now runs on this server/)).toBeTruthy()
    expect(
      bodies.map((b) => (JSON.parse(b) as { replace: boolean }).replace),
    ).toEqual([false, true])
  })

  it('blocks delete while a connector is up, then forces through step-up', async () => {
    let applies = 0
    const calls = stub((url, init) => {
      if (init?.method !== 'DELETE') return undefined
      if (url.includes('dry_run=true')) {
        return url.includes('force=true')
          ? json({ plan: {}, cnames: ['app.example.com'], critical: true })
          : json(
              { error: 'tunnel_has_connectors', message: 'a connector is up' },
              409,
            )
      }
      applies += 1
      return applies === 1
        ? json({ error: 'step_up_required', message: 'step up' }, 403)
        : json({ id: 't1', deleted: true, removed_cnames: [] })
    })
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Delete tunnel'))
    expect(await screen.findByText('a connector is up')).toBeTruthy()
    fireEvent.click(screen.getByText('Delete while connected'))
    expect(
      await screen.findByText('app.example.com', { selector: 'li' }),
    ).toBeTruthy()
    fireEvent.click(screen.getAllByText('Delete tunnel').at(-1) as HTMLElement)
    await waitFor(() =>
      expect(
        calls.filter((c) => c.startsWith('DELETE') && !c.includes('dry_run')),
      ).toHaveLength(1),
    )
  })

  it('previews hostnames as a diff before applying and links a dns conflict', async () => {
    const bodies: { dry_run: boolean }[] = []
    stub((_url, init) => {
      if (init?.method !== 'PUT') return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      bodies.push(body)
      if (body.dry_run) {
        return json({
          plan: {},
          diff: [
            {
              op: 'add',
              hostname: 'app.example.com',
              service: 'http://localhost:8080',
            },
          ],
          critical: false,
        })
      }
      return json(
        {
          error: 'dns_conflict',
          message: 'a record already exists',
          hostname: 'app.example.com',
          record_id: 'r1',
        },
        409,
      )
    })
    const onSelectTab = vi.fn()
    renderWithQueryI18n(
      <TunnelsTab hub={hub} canWrite onSelectTab={onSelectTab} />,
    )
    fireEvent.click(await screen.findByText('Hostnames'))
    fireEvent.click(await screen.findByText('Preview changes'))
    expect(await screen.findByText('Add')).toBeTruthy()
    fireEvent.click(screen.getByText('Apply'))
    fireEvent.click(await screen.findByText(/Open DNS records/))
    expect(onSelectTab).toHaveBeenCalledWith('dns', {
      zone: 'z1',
      record: 'r1',
    })
    expect(bodies.map((b) => b.dry_run)).toEqual([true, false])
  })

  it('says the dns write grant is missing on a dry run', async () => {
    stub((_url, init) =>
      init?.method === 'PUT'
        ? json(
            {
              error: 'missing_grant',
              message: 'missing grant',
              action: 'cloudflare.dns.write',
            },
            403,
          )
        : undefined,
    )
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Hostnames'))
    fireEvent.click(await screen.findByText('Preview changes'))
    expect(
      await screen.findByText(/DNS write grant is missing for a zone/),
    ).toBeTruthy()
  })

  it('says a deny policy blocked the apply', async () => {
    stub((_url, init) => {
      if (init?.method !== 'PUT') return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({ plan: {}, diff: [], critical: false })
        : json({ error: 'forbidden', message: 'denied' }, 403)
    })
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Hostnames'))
    fireEvent.click(await screen.findByText('Preview changes'))
    await screen.findByText('Nothing would change.')
    fireEvent.click(screen.getByText('Apply'))
    expect(await screen.findByText('Blocked by a deny policy.')).toBeTruthy()
  })

  it('asks for step-up when applying a critical plan is refused', async () => {
    stub((_url, init) => {
      if (init?.method !== 'PUT') return undefined
      const body = JSON.parse(init.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({ plan: {}, diff: [], critical: true })
        : json({ error: 'step_up_required', message: 'step up' }, 403)
    })
    renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Hostnames'))
    fireEvent.click(await screen.findByText('Preview changes'))
    expect(await screen.findByText(/repoints an existing record/)).toBeTruthy()
    fireEvent.click(screen.getByText('Apply'))
    expect(await screen.findByRole('dialog')).toBeTruthy()
  })

  it('hides quietly on 501', async () => {
    stub((url) =>
      url.endsWith('/tunnels')
        ? json({ error: 'not configured' }, 501)
        : undefined,
    )
    const { container } = renderWithQueryI18n(<TunnelsTab hub={hub} canWrite />)
    await waitFor(() => expect(container.textContent).toBe(''))
  })
})
