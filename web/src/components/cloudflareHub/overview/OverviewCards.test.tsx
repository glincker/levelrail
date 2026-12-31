import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { OverviewCards } from './OverviewCards'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const full = {
  health: {
    status: 'degraded',
    token: { valid: true, expires_at: null },
    last_sync_at: '2026-12-13T10:00:00Z',
  },
  drift: { total: 3, by_kind: { dns: 2, tunnel: 1, access: 0 } },
  protect: { posture: 'partial', apps_open: 2, apps_protected: 5 },
  certs: {
    expiring: [
      {
        id: 'c1',
        hostname: 'app.example.com',
        kind: 'edge',
        expires_at: new Date(Date.now() + 3 * 86_400_000).toISOString(),
      },
    ],
    warn_days: 14,
  },
  activity: [
    {
      id: 'a1',
      at: '2026-12-13T10:00:00Z',
      by: 'ana',
      action: 'dns.update',
      target: 'www',
      result: 'ok',
    },
  ],
}

function stub(res: Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(res.clone())),
  )
}

describe('OverviewCards', () => {
  it('renders every card and deep links into its tab', async () => {
    stub(json(full))
    const onSelect = vi.fn()
    renderWithQueryI18n(<OverviewCards onSelectTab={onSelect} />)
    expect(await screen.findByText('Degraded')).toBeTruthy()
    expect(screen.getByText('Partly protected')).toBeTruthy()
    expect(screen.getByText('app.example.com')).toBeTruthy()
    expect(screen.getByText(/dns.update www/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Review drift' }))
    expect(onSelect).toHaveBeenCalledWith('drift')
    fireEvent.click(screen.getByRole('button', { name: 'Open certificates' }))
    expect(onSelect).toHaveBeenCalledWith('certificates')
  })

  it('shows the action once and a target only when it adds information', async () => {
    stub(
      json({
        ...full,
        activity: [
          {
            id: 'a1',
            at: '2026-12-13T10:00:00Z',
            by: 'ana',
            action: 'cloudflare.sync.tunnels',
            target: 'tunnels',
            result: 'ok',
          },
          {
            id: 'a2',
            at: '2026-12-13T10:01:00Z',
            by: 'ana',
            action: 'cloudflare.dns.update',
            target: 'www.example.com',
            result: 'ok',
          },
        ],
      }),
    )
    renderWithQueryI18n(<OverviewCards onSelectTab={vi.fn()} />)
    expect(await screen.findByText('Sync run')).toBeTruthy()
    expect(screen.queryByText(/tunnels tunnels/)).toBeNull()
    expect(screen.getByText(/www\.example\.com/)).toBeTruthy()
    expect(screen.queryByText(/cloudflare\.dns\.update/)).toBeNull()
  })

  it('shows empty states with one action when sections are empty', async () => {
    stub(
      json({
        ...full,
        drift: { total: 0, by_kind: { dns: 0, tunnel: 0, access: 0 } },
        certs: { expiring: [], warn_days: 14 },
        activity: [],
      }),
    )
    renderWithQueryI18n(<OverviewCards onSelectTab={vi.fn()} />)
    expect(
      await screen.findByText('Everything matches the last sync.'),
    ).toBeTruthy()
    expect(screen.getByText('No changes recorded yet.')).toBeTruthy()
    expect(screen.getByText('None expire within 14 days.')).toBeTruthy()
  })

  it('stays quiet on error and hides on 501', async () => {
    stub(json({ error: 'x' }, 500))
    const { unmount } = renderWithQueryI18n(
      <OverviewCards onSelectTab={vi.fn()} />,
    )
    expect(
      await screen.findByText('The overview could not be loaded.'),
    ).toBeTruthy()
    unmount()
    stub(json({ error: 'off' }, 501))
    const { container } = renderWithQueryI18n(
      <OverviewCards onSelectTab={vi.fn()} />,
    )
    await new Promise((r) => setTimeout(r, 30))
    expect(container.textContent).toBe('')
  })

  it('shows per-section errors, not skeletons, when sections are missing', async () => {
    stub(json({ activity: null }))
    renderWithQueryI18n(<OverviewCards onSelectTab={vi.fn()} />)
    expect(
      (await screen.findAllByText('This section could not be loaded.')).length,
    ).toBe(5)
  })

  it('notes a failed section with a Retry that refetches the overview', async () => {
    stub(json({ ...full, section_errors: { certs: 'timeout' } }))
    renderWithQueryI18n(<OverviewCards onSelectTab={vi.fn()} />)
    expect(
      await screen.findByText('This section could not be loaded.'),
    ).toBeTruthy()
    expect(screen.getByText('Degraded')).toBeTruthy()
    const calls = vi.mocked(fetch).mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(vi.mocked(fetch).mock.calls.length).toBeGreaterThan(calls),
    )
  })
})
