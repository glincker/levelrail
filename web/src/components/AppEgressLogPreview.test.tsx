import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppEgressLogPreview } from './AppEgressLogPreview'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

function mockApi(names: unknown[], records: unknown[], denied: unknown[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/egress-log')
              ? { app: 'web', retention_hours: 24, records, denied }
              : { app: 'web', names },
          ),
        ),
      ),
    ),
  )
}

function renderPreview() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AppEgressLogPreview appName="web" />
    </QueryClientProvider>,
    { wrapper: AllI18n },
  )
}

const record = (qname: string) => ({
  app: 'web',
  qname,
  seen_at: '2026-01-01T00:00:00Z',
})

describe('AppEgressLogPreview', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists blocked lookups first and can show all, skipping mesh names', async () => {
    mockApi(
      [
        { name: 'bad.example', would_deny: true },
        { name: 'ok.example', would_deny: false },
      ],
      [record('bad.example.'), record('ok.example.'), record('db.internal.')],
    )
    renderPreview()
    expect(await screen.findByText('bad.example')).toBeInTheDocument()
    expect(screen.queryByText('ok.example')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Blocked only' }))
    expect(screen.getByText('ok.example')).toBeInTheDocument()
    expect(screen.queryByText('db.internal')).not.toBeInTheDocument()
  })

  it('offers one action when nothing is saved', async () => {
    mockApi([], [])
    renderPreview()
    expect(await screen.findByText('No lookups saved yet')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Check again' }),
    ).toBeInTheDocument()
  })

  it('shows denied connections even when no lookups were saved', async () => {
    mockApi(
      [],
      [],
      [
        {
          host: '203.0.113.9',
          port: 443,
          proto: 'tcp',
          verdict: 'deny',
          count: 4,
          first_seen: '2026-01-01T00:00:00Z',
          last_seen: '2026-01-01T00:05:00Z',
        },
      ],
    )
    renderPreview()
    expect(await screen.findByText('203.0.113.9:443/tcp')).toBeInTheDocument()
    expect(screen.getByText('Denied connections: 1')).toBeInTheDocument()
  })

  it('says so when the log cannot be read, and hides when not allowed', async () => {
    const answer = (status: number) =>
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'log store down' }), { status }),
        ),
      )
    vi.stubGlobal('fetch', answer(500))
    renderPreview()
    expect(await screen.findByText(/log store down/)).toBeInTheDocument()
    cleanup()
    vi.stubGlobal('fetch', answer(403))
    renderPreview()
    expect(await screen.findByText(/log store down/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /retry|try again/i }),
    ).not.toBeInTheDocument()
  })
})
