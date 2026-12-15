import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { DoItem } from '@/queries/digitaloceanHub'
import { DropletSheet } from './DropletSheet'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const droplet: DoItem = {
  provider: 'digitalocean',
  kind: 'droplets',
  id: '42',
  name: 'web-1',
  status: 'active',
  region: 'nyc3',
  size: 's-1vcpu-1gb',
  ips: ['203.0.113.7'],
  tags: ['prod'],
  created_at: '2026-12-01T00:00:00Z',
  attrs: { public_ipv4: '203.0.113.7' },
}

interface Call {
  method: string
  url: string
  body: Record<string, unknown>
}

function stub(plan: unknown, apply?: Response) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      await Promise.resolve()
      const body =
        typeof init?.body === 'string'
          ? (JSON.parse(init.body) as Record<string, unknown>)
          : {}
      calls.push({ method: init?.method ?? 'GET', url, body })
      if (body.dry_run === true) return new Response(JSON.stringify(plan))
      return (
        apply?.clone() ??
        new Response(JSON.stringify({ actions: [{ id: '9' }] }))
      )
    }),
  )
  return calls
}

const writes = (calls: Call[]) =>
  calls.filter((c) => c.url.startsWith('/api/v1/digitalocean'))

const plan = (critical: boolean) => ({
  dry_run: true,
  resource: { kind: 'droplets', id: '42', name: 'web-1' },
  current: droplet,
  change: { action: 'reboot' },
  critical,
  step_up: { required: critical, reason: critical ? 'powers it off' : '' },
})

describe('droplet writes', () => {
  it('runs the dry run first and applies only after confirmation', async () => {
    const calls = stub(plan(false))
    renderWithQueryI18n(<DropletSheet item={droplet} onClose={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Reboot' }))
    const apply = await screen.findAllByRole('button', { name: 'Reboot' })
    await waitFor(() => expect(calls.length).toBeGreaterThan(0))
    expect(calls.every((c) => c.body.dry_run === true)).toBe(true)
    fireEvent.click(apply[apply.length - 1] as HTMLElement)
    await waitFor(() =>
      expect(calls.some((c) => c.body.dry_run !== true)).toBe(true),
    )
    expect(calls[0]?.body.dry_run).toBe(true)
  })

  it('shows the critical plan and step-up reason before any write', async () => {
    const calls = stub(plan(true))
    renderWithQueryI18n(<DropletSheet item={droplet} onClose={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Power off' }))
    expect(await screen.findByText('Critical')).toBeTruthy()
    expect(screen.getByText(/powers it off/)).toBeTruthy()
    expect(calls.every((c) => c.body.dry_run === true)).toBe(true)
  })

  it('routes power_cycle through step-up when the plan requires it', async () => {
    const calls = stub({
      ...plan(true),
      change: { action: 'power_cycle' },
      step_up: { required: true, reason: 'cuts power to the droplet' },
    })
    renderWithQueryI18n(<DropletSheet item={droplet} onClose={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Power cycle' }))
    expect(await screen.findByText('Critical')).toBeTruthy()
    const buttons = await screen.findAllByRole('button', {
      name: 'Power cycle',
    })
    fireEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(await screen.findByRole('dialog')).toBeTruthy()
    expect(writes(calls).every((c) => c.body.dry_run === true)).toBe(true)
  })

  it('routes a tag removal through step-up when the plan requires it', async () => {
    const calls = stub({
      ...plan(true),
      change: { remove: ['prod'] },
      step_up: { required: true, reason: 'a firewall targets prod' },
    })
    renderWithQueryI18n(<DropletSheet item={droplet} onClose={() => {}} />)
    fireEvent.change(screen.getByLabelText('Tags (comma separated)'), {
      target: { value: '' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview tags' }))
    expect(await screen.findByText('Critical')).toBeTruthy()
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>('button', { name: 'Apply tags' })
          .disabled,
      ).toBe(false),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Apply tags' }))
    expect(await screen.findByRole('dialog')).toBeTruthy()
    expect(writes(calls).every((c) => c.body.dry_run === true)).toBe(true)
  })

  it('shows the returned tags after a partial tag failure', async () => {
    const calls = stub(
      { ...plan(false), change: { add: ['edge'], remove: ['prod'] } },
      new Response(
        JSON.stringify({ error: 'tag edge failed', tags: ['prod', 'blue'] }),
        { status: 502 },
      ),
    )
    renderWithQueryI18n(<DropletSheet item={droplet} onClose={() => {}} />)
    const input = screen.getByLabelText('Tags (comma separated)')
    fireEvent.change(input, { target: { value: 'edge' } })
    fireEvent.click(screen.getByRole('button', { name: 'Preview tags' }))
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>('button', { name: 'Apply tags' })
          .disabled,
      ).toBe(false),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Apply tags' }))
    expect((await screen.findByRole('alert')).textContent).toContain(
      'tag edge failed',
    )
    await waitFor(() =>
      expect((input as HTMLInputElement).value).toBe('prod, blue'),
    )
    expect(calls.some((c) => c.body.dry_run === false)).toBe(true)
  })
})
