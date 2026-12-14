import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import DnsTab from './DnsTab'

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
  nameservers: [],
  settings: {},
}
const record = (over: Record<string, unknown> = {}) => ({
  id: 'r1',
  type: 'A',
  name: 'www.example.com',
  content: '203.0.113.10',
  ttl: 1,
  proxied: true,
  managed_by: null,
  modified_at: '2026-12-01T00:00:00Z',
  ...over,
})

type Handler = (url: string, init?: RequestInit) => Response | undefined

function stub(extra: Handler, items: unknown[] = [record()]) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.endsWith('/dns') && !init?.method) {
        return Promise.resolve(json({ items }))
      }
      return Promise.resolve(json({ zones: [zone] }))
    }),
  )
  return calls
}

describe('DnsTab', () => {
  it('lists records from the items shape and shows Auto ttl', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    expect(await screen.findByText('www.example.com')).toBeTruthy()
    expect(screen.getByText('Auto')).toBeTruthy()
  })

  it('shows the empty state when no zone exists', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ zones: [] }))),
    )
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    expect(await screen.findByText('No Cloudflare zones found')).toBeTruthy()
  })

  it('offers Edit anyway on 409 and retries forced through step-up', async () => {
    let forced = 0
    const calls = stub((url, init) => {
      if (init?.method !== 'PATCH') return undefined
      if (!url.includes('force=true')) {
        return json({ error: 'not_managed', message: 'not managed' }, 409)
      }
      forced += 1
      return forced === 1
        ? json({ error: 'step up needed', code: 'step_up_required' }, 403)
        : json(record())
    })
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Edit www.example.com'))
    fireEvent.click(await screen.findByText('Save'))
    fireEvent.click(await screen.findByText('Edit anyway'))
    expect(
      await screen.findByText('This change needs a fresh confirmation.'),
    ).toBeTruthy()
    expect(calls.filter((c) => c.includes('force=true'))).toHaveLength(1)
  })

  it('previews an import as a diff, then applies it', async () => {
    const bodies: { dry_run: boolean }[] = []
    stub((url, init) => {
      if (!url.endsWith('/import')) return undefined
      const body = JSON.parse(init?.body as string) as { dry_run: boolean }
      bodies.push(body)
      return json({
        plan: {
          create: [record({ id: '', name: 'new.example.com' })],
          update: [],
          delete: [record({ id: 'r9', name: 'old.example.com' })],
        },
        applied: !body.dry_run,
        errors: [],
      })
    })
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Import'))
    fireEvent.change(
      await screen.findByLabelText('Paste a zone file or JSON'),
      {
        target: { value: 'new 300 IN A 203.0.113.9' },
      },
    )
    fireEvent.click(screen.getByText('Preview changes'))
    expect(await screen.findByText(/new\.example\.com/)).toBeTruthy()
    expect(screen.getByText(/old\.example\.com/)).toBeTruthy()
    fireEvent.click(screen.getByText('Apply import'))
    await waitFor(() =>
      expect(bodies.map((b) => b.dry_run)).toEqual([true, false]),
    )
  })

  it('shows the server message with its line for bad BIND input', async () => {
    stub((url) =>
      url.endsWith('/import')
        ? json({ error: 'line 3: unknown record type' }, 400)
        : undefined,
    )
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Import'))
    fireEvent.change(
      await screen.findByLabelText('Paste a zone file or JSON'),
      {
        target: { value: 'bad' },
      },
    )
    fireEvent.click(screen.getByText('Preview changes'))
    expect(await screen.findByText(/line 3/)).toBeTruthy()
  })

  it('downloads an export as a file', async () => {
    const create = vi.fn(() => 'blob:x')
    vi.stubGlobal('URL', { createObjectURL: create, revokeObjectURL: vi.fn() })
    const calls = stub((url) =>
      url.includes('/export')
        ? new Response('$ORIGIN example.com.', { status: 200 })
        : undefined,
    )
    renderWithQueryI18n(<DnsTab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Export BIND'))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(calls.some((c) => c.includes('/export?format=bind'))).toBe(true)
  })
})
