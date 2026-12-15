import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { DriftAlertsRow } from './DriftAlertsRow'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })

const setting = (key: string, value: unknown) => ({ key, value })

function stub(enabled: boolean) {
  const puts: { url: string; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') {
        puts.push({ url, body: init.body as string })
        return Promise.resolve(json(setting('k', true)))
      }
      return Promise.resolve(
        json({
          settings: [
            setting('cloudflare.drift_alert_enabled', enabled),
            setting('cloudflare.drift_alert_min_total', 3),
            setting('cloudflare.drift_alert_critical_kinds', ['dns']),
            setting('cloudflare.drift_alert_cooldown_mins', 60),
          ],
        }),
      )
    }),
  )
  return puts
}

describe('DriftAlertsRow', () => {
  it('renders nothing when the settings are absent', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ settings: [] }))),
    )
    const { container } = renderWithQueryI18n(<DriftAlertsRow />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows only the toggle and the link while disabled', async () => {
    stub(false)
    renderWithQueryI18n(<DriftAlertsRow />)
    expect(await screen.findByRole('switch')).toBeInTheDocument()
    expect(screen.queryByRole('group', { name: 'Critical kinds' })).toBeNull()
    expect(
      screen.getByRole('link', { name: 'Event webhooks' }),
    ).toHaveAttribute('href', '/settings/event-webhooks')
  })

  it('saves a kind toggle and a stepper change live', async () => {
    const puts = stub(true)
    renderWithQueryI18n(<DriftAlertsRow />)
    fireEvent.click(await screen.findByRole('button', { name: 'Tunnels' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]?.url).toContain('cloudflare.drift_alert_critical_kinds')
    expect(JSON.parse(puts[0]?.body ?? '')).toEqual({
      value: ['dns', 'tunnel'],
    })
    const incs = screen.getAllByRole('button', { name: /ncrease/ })
    fireEvent.click(incs[0] as HTMLElement)
    await waitFor(() => expect(puts).toHaveLength(2))
    expect(puts[1]?.url).toContain('cloudflare.drift_alert_min_total')
    expect(JSON.parse(puts[1]?.body ?? '')).toEqual({ value: '4' })
  })
})
