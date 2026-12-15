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

function stub(plan: unknown) {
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
      return new Response(JSON.stringify({ actions: [{ id: '9' }] }))
    }),
  )
  return calls
}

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
})
