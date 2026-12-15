import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { HetznerItem } from '@/queries/hetznerHub'
import { FirewallSheet } from './FirewallSheet'
import { ServerSheet } from './ServerSheet'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const server: HetznerItem = {
  provider: 'hetzner',
  kind: 'servers',
  id: '42',
  name: 'web-1',
  status: 'running',
  location: 'fsn1',
  labels: { env: 'prod' },
  created_at: '2026-12-01T00:00:00Z',
  attrs: { server_type: 'cx22', ipv4: '203.0.113.7' },
}
const firewall: HetznerItem = {
  ...server,
  kind: 'firewalls',
  id: '7',
  name: 'edge',
  attrs: {},
}
const rule = (port: string) => ({
  direction: 'in',
  protocol: 'tcp',
  port,
  source_ips: ['0.0.0.0/0'],
  destination_ips: [],
})

interface Call {
  method: string
  url: string
  body: Record<string, unknown>
}

function stub(answer: (c: Call) => unknown) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      await Promise.resolve()
      const c: Call = {
        method: init?.method ?? 'GET',
        url,
        body:
          typeof init?.body === 'string'
            ? (JSON.parse(init.body) as Record<string, unknown>)
            : {},
      }
      calls.push(c)
      return new Response(JSON.stringify(answer(c)))
    }),
  )
  return calls
}

const plan = (current: unknown, change: unknown, critical: boolean) => ({
  dry_run: true,
  resource: { kind: 'servers', id: '42', name: 'web-1' },
  current,
  change,
  critical,
  step_up: { required: critical, reason: critical ? 'powers it off' : '' },
})

describe('server writes', () => {
  it('shows the dry run plan with the step-up notice before any apply', async () => {
    const calls = stub(() => plan(server, { action: 'shutdown' }, true))
    renderWithQueryI18n(<ServerSheet item={server} onClose={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Shut down' }))
    expect(await screen.findByText('Critical')).toBeTruthy()
    expect(screen.getByText(/powers it off/)).toBeTruthy()
    expect(calls.every((c) => c.body.dry_run === true)).toBe(true)
    expect(screen.getAllByRole('button', { name: 'Shut down' })).toHaveLength(2)
  })

  it('keeps delete disabled until the server name is typed', async () => {
    stub(() => plan(server, { delete: true, confirm: 'web-1' }, true))
    renderWithQueryI18n(<ServerSheet item={server} onClose={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    const input = await screen.findByLabelText('Type web-1 to confirm')
    const apply = screen
      .getAllByRole('button', { name: 'Delete' })
      .slice(-1)[0] as HTMLElement
    expect((apply as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(input, { target: { value: 'web-1' } })
    await waitFor(() =>
      expect((apply as HTMLButtonElement).disabled).toBe(false),
    )
  })
})

describe('firewall rules', () => {
  it('shows the removed rule as a diff before apply', async () => {
    const fw = {
      id: '7',
      name: 'edge',
      rules: [rule('22'), rule('80')],
      applied_to: 1,
    }
    const calls = stub((c) =>
      (c.body.rules as unknown[]).length === 0
        ? plan(fw, { rules: [], removed: 2 }, true)
        : plan(fw, { rules: c.body.rules, removed: 1 }, true),
    )
    renderWithQueryI18n(<FirewallSheet item={firewall} onClose={() => {}} />)
    const removes = await screen.findAllByRole('button', { name: 'Remove' })
    fireEvent.click(removes[0] as HTMLElement)
    fireEvent.click(screen.getByRole('button', { name: 'Preview change' }))
    const diff = await screen.findByRole('list', { name: 'Rule changes' })
    expect(diff.textContent).toContain('tcp:22')
    expect(diff.textContent).not.toContain('tcp:80')
    expect(calls.every((c) => c.body.dry_run === true)).toBe(true)
    expect(screen.getByRole('button', { name: 'Apply rules' })).toBeTruthy()
  })
})
