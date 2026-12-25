import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { FirewallTestProviders } from '../../test/firewallI18n'
import { mockFirewallApi } from '../../test/firewallApi'
import { RuleEditor } from './RuleEditor'
import { ScannersCard } from './ScannersCard'
import { useFirewallActions } from './useFirewallActions'

afterEach(() => vi.unstubAllGlobals())

const base = '/api/v1/firewall/edge'

function install(routes: Record<string, unknown>) {
  const api = mockFirewallApi(routes)
  vi.stubGlobal('fetch', vi.fn(api.fn))
  return api
}

it('previews a rule for an app, then saves it to try first', async () => {
  const user = userEvent.setup()
  const onDone = vi.fn()
  const api = install({
    [`GET ${base}/status`]: { geo_active: false },
    [`GET ${base}/rules`]: [],
    'GET /api/v1/domains': [{ domain: 'app.example.com', service_name: 'web' }],
    [`POST ${base}/rules/preview`]: {
      scanned: 900,
      matched: 12,
      matched_ok: 3,
      clients: 2,
      samples: [
        { method: 'GET', host: 'app.example.com', path: '/admin/x', count: 12 },
      ],
      unsupported: [],
    },
    [`POST ${base}/rules`]: {},
  })
  render(
    <FirewallTestProviders>
      <RuleEditor initialScope="" onDone={onDone} />
    </FirewallTestProviders>,
  )
  await user.type(await screen.findByLabelText('Condition 1 value'), '/admin')
  await user.selectOptions(screen.getByLabelText('Action'), 'deny')
  await screen.findByRole('option', { name: 'App: web' })
  await user.selectOptions(screen.getByLabelText(/Applies to/), 'app:web')
  await user.click(screen.getByRole('button', { name: 'Preview matches' }))
  expect(
    await screen.findByText(/matched 12 of the last 900 requests/),
  ).toBeInTheDocument()
  expect(screen.getByText(/3 of them got a normal answer/)).toBeInTheDocument()

  await user.type(screen.getByLabelText('Name'), 'Block admin')
  await user.click(screen.getByRole('switch', { name: 'Try it first' }))
  await user.click(screen.getByRole('button', { name: 'Create rule' }))
  await waitFor(() => expect(onDone).toHaveBeenCalled())
  const saved = api.calls.find((c) => c.path === `${base}/rules` && c.body)
  expect(JSON.parse(saved?.body ?? '{}')).toMatchObject({
    scope: 'app:web',
    dry_run: true,
    action: 'deny',
  })
})

function Scanners() {
  const actions = useFirewallActions({ scope: '', onCreateRule: vi.fn() })
  return <ScannersCard actions={actions} />
}

it('blocks a suggested scanner with one click', async () => {
  const user = userEvent.setup()
  const api = install({
    [`GET ${base}/scanners`]: [
      {
        ip: '203.0.113.9',
        kind: 'probe_paths',
        probes: 5,
        not_found: 5,
        paths: ['/.git/config'],
        hosts: ['app.example.com'],
        user_agent: 'x',
        first_seen: '2026-12-24T10:00:00Z',
        last_seen: '2026-12-24T10:00:00Z',
      },
    ],
    [`GET ${base}/settings`]: {
      scanner_mode: 'suggest',
      bans_enabled: false,
      scanner_paths: [],
      default_scanner_paths: ['/.git/'],
    },
    [`POST ${base}/block`]: {},
  })
  render(
    <FirewallTestProviders>
      <Scanners />
    </FirewallTestProviders>,
  )
  await user.click(
    await screen.findByRole('button', { name: 'Block 203.0.113.9' }),
  )
  await waitFor(() =>
    expect(
      api.calls.some(
        (c) => c.method === 'POST' && c.body?.includes('203.0.113.9'),
      ),
    ).toBe(true),
  )
  expect(
    screen.queryByRole('option', { name: 'Block for a while' }),
  ).not.toBeInTheDocument()
})
