import type { ReactNode } from 'react'
import { cleanup, fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ProviderHubPage } from './ProviderHubPage'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({
    children,
    actions,
  }: {
    children?: ReactNode
    actions?: ReactNode
  }) => (
    <div>
      {actions}
      {children}
    </div>
  ),
}))
vi.mock('@/components/AddNodeWizard', () => ({
  AddNodeWizard: ({ triggerLabel }: { triggerLabel?: string }) => (
    <button type="button">{triggerLabel}</button>
  ),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="#x">{children}</a>,
  useNavigate: () => vi.fn(),
}))

const srv = (id: string, state: string) => ({
  provision_id: id,
  name: `srv-${id}`,
  region: 'fr-par-1',
  size: 'S',
  state,
  hourly_price_micros: 17_000,
  currency: 'EUR',
  created_at: new Date().toISOString(),
  actor: 'dana',
  counted_in_budget: true,
})

function hub(over: Record<string, unknown> = {}) {
  return {
    provider: {
      id: 'scaleway',
      name: 'Scaleway',
      summary: 'EU cloud',
      links: {},
    },
    plugin: { installed: true, enabled: true, version: '0.4.2', signed: true },
    credential: { stored: true, last_verified_at: null, state: 'ok' },
    servers: { items: [srv('1', 'running'), srv('2', 'unknown_outcome')] },
    spend: {
      currency: 'EUR',
      committed_micros: 9_360_000,
      hourly_burn_micros: 34_000,
      applicable_budgets: [
        {
          id: 'b',
          scope: 'provider',
          limit_micros: 12_000_000,
          used_micros: 9_360_000,
          warn_percent: 75,
          state: 'warning',
        },
      ],
    },
    activity: [
      {
        kind: 'server.create',
        outcome: 'ok',
        at: new Date().toISOString(),
        actor: 'dana',
        message: 'Created web-1',
      },
    ],
    actions: {
      can_add_server: true,
      can_rotate_credential: true,
      can_disconnect: true,
      can_update: true,
      can_uninstall: true,
    },
    ...over,
  }
}

function stub(body: unknown, next?: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      await Promise.resolve()
      const b = url.includes('cursor=') && next ? next : body
      return new Response(JSON.stringify(b), { status: 200 })
    }),
  )
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ProviderHubPage', () => {
  it('shows figures, servers, unknown outcome and activity', async () => {
    stub(hub())
    renderWithQueryI18n(<ProviderHubPage providerId="scaleway" />)
    expect(await screen.findByText('srv-1')).toBeTruthy()
    expect(screen.getByText('Outcome unknown')).toBeTruthy()
    expect(screen.getByText(/did not confirm this server/)).toBeTruthy()
    expect(screen.getByText('78%')).toBeTruthy()
    expect(screen.getByText('Created web-1')).toBeTruthy()
    expect(screen.getByText('Signed')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Add server' })).toBeTruthy()
  })

  it('colours the budget bar by state', async () => {
    const blocked = hub()
    blocked.spend.applicable_budgets[0]!.state = 'blocked'
    stub(blocked)
    renderWithQueryI18n(<ProviderHubPage providerId="scaleway" />)
    const [bar] = await screen.findAllByRole('progressbar')
    expect(bar?.className).toContain('bg-tone-danger-solid')
  })

  it('offers the next action when empty and disables actions for a viewer', async () => {
    stub(
      hub({
        servers: { items: [] },
        spend: { currency: 'EUR' },
        activity: [],
        actions: {},
      }),
    )
    renderWithQueryI18n(<ProviderHubPage providerId="scaleway" />)
    expect(await screen.findByText('No servers yet')).toBeTruthy()
    const add = screen.getByRole('button', { name: 'Add server' })
    expect((add as HTMLButtonElement).disabled).toBe(true)
    const reasonId = add.getAttribute('aria-describedby') ?? ''
    expect(document.getElementById(reasonId)?.textContent).toBeTruthy()
  })

  it('loads the next page by cursor', async () => {
    stub(
      hub({ servers: { items: [srv('1', 'running')], next_cursor: 'p2' } }),
      hub({ servers: { items: [srv('9', 'running')] } }),
    )
    renderWithQueryI18n(<ProviderHubPage providerId="scaleway" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Load more' }))
    expect(await screen.findByText('srv-9')).toBeTruthy()
    expect(screen.getByText('srv-1')).toBeTruthy()
  })
})
