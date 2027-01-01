import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { QueryClient } from '@tanstack/react-query'
import { renderInRouter } from '../../test/renderInRouter'
import {
  jsonResponse,
  proxyDomain,
  proxyIntegration,
  stubFetch,
} from '../../test/proxyTestUtils'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import { ProxyPageView } from './ProxyPageView'
import type { RouteRow } from './proxyModel'
import { traceCommand } from './routeCommands'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))

const net = {
  domain: 'app.example.com',
  app: 'web',
  node_id: 'n1',
  is_local_node: true,
  port: 80,
  reachable: true,
  tls_status: 'healthy',
}

function stub(over: Record<string, () => Response> = {}) {
  return stubFetch({
    'GET /api/v1/network/proxy': () => jsonResponse({ domains: [net] }),
    'GET /api/v1/users': () =>
      jsonResponse([{ email: 'root', abilities: ['root'] }]),
    'GET /api/v1/domains/standalone': () => jsonResponse([]),
    'GET /api/v1/system/proxy-integration': () =>
      jsonResponse(
        proxyIntegration({
          provider: 'traefik',
          domains: [proxyDomain()],
        }),
      ),
    ...over,
  })
}

async function mount() {
  await renderInRouter(
    <ProxyPageView />,
    new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  )
}

const setupCalls = (fetch: ReturnType<typeof stub>) =>
  fetch.mock.calls.filter(([, init]) => init?.method === 'POST')

beforeEach(() => setStoredUsername('root'))
afterEach(() => {
  clearStoredUsername()
  vi.unstubAllGlobals()
})

describe('ProxyPageView', () => {
  it('traces a request through the steps the server reports', async () => {
    stub({
      'POST /api/v1/apps/web/domains/app.example.com/policies/preview': () =>
        jsonResponse({
          steps: [
            {
              stage: 'forwarders',
              outcome: 'forwarder 1 (/docs): proxied to https://docs.test as /',
              final: true,
            },
          ],
        }),
    })
    await mount()
    fireEvent.change(await screen.findByLabelText('URL'), {
      target: { value: 'app.example.com/docs' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Trace' }))
    expect(await screen.findByText('Lands on')).toBeTruthy()
    expect(screen.getByText('docs.test')).toBeTruthy()
  })

  it('traces a direct route through its path forwarders', async () => {
    stub({
      'GET /api/v1/network/proxy': () => jsonResponse({ domains: [] }),
      'GET /api/v1/domains/standalone': () =>
        jsonResponse([
          {
            domain: 'direct.example.com',
            target: '127.0.0.1:19101',
            target_kind: 'port',
          },
        ]),
      'POST /api/v1/apps/_standalone/domains/direct.example.com/policies/preview':
        () =>
          jsonResponse({
            steps: [
              {
                stage: 'forwarders',
                outcome:
                  'forwarder 1 (prefix /b): proxied to http://127.0.0.1:19102 as /b/',
                final: true,
              },
            ],
          }),
    })
    await mount()
    fireEvent.change(await screen.findByLabelText('URL'), {
      target: { value: 'https://direct.example.com/b/' },
    })
    await screen.findAllByText('direct.example.com')
    fireEvent.click(screen.getByRole('button', { name: 'Trace' }))
    expect(await screen.findByText('127.0.0.1:19102')).toBeVisible()
    expect(screen.getByText(/forwarder 1 \(prefix \/b\)/)).toBeVisible()
  })

  it('offers path rules on a direct route and links to its route page', async () => {
    stub({
      'GET /api/v1/network/proxy': () => jsonResponse({ domains: [] }),
      'GET /api/v1/domains/standalone': () =>
        jsonResponse([
          {
            domain: 'direct.example.com',
            target: '127.0.0.1:19101',
            target_kind: 'port',
          },
        ]),
    })
    await mount()
    const links = await screen.findAllByRole('link', {
      name: 'direct.example.com',
    })
    expect(links[0]?.getAttribute('href')).toContain('app=_standalone')
    fireEvent.click(
      screen.getAllByRole('button', {
        name: 'Actions for direct.example.com',
      })[0] as HTMLElement,
    )
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Path rules' }))
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith({
        to: '/domains/$domain',
        params: { domain: 'direct.example.com' },
        search: { app: '_standalone', tab: 'forwarding' },
      }),
    )
  })

  it('traces a route from its example chip and offers the same trace as a command', async () => {
    const fetch = stub({
      'POST /api/v1/apps/web/domains/app.example.com/policies/preview': () =>
        jsonResponse({
          steps: [
            {
              stage: 'redirects',
              outcome: '308 redirect to /docs/ (trailing slash added)',
              final: true,
            },
          ],
        }),
    })
    await mount()
    const chips = await screen.findAllByRole('button', {
      name: 'app.example.com',
    })
    expect(setupCalls(fetch)).toHaveLength(0)
    fireEvent.click(chips.at(-1) as HTMLElement)
    expect(await screen.findByText('Redirects to')).toBeTruthy()
    expect(screen.getByText('/docs/')).toBeTruthy()
    expect(
      screen.getByText(
        'levelrail-cli domains explain web app.example.com --path / --method GET',
      ),
    ).toBeTruthy()
  })

  it('never offers a HEAD check as a command that would hang', () => {
    const row = { type: 'standalone', domain: 'a.test' } as RouteRow
    expect(traceCommand(row, "/x'y", 'HEAD')).toBe(
      `curl -sS -I 'https://a.test/x'\\''y'`,
    )
  })

  it('says so when no route answers for a host', async () => {
    const fetch = stub()
    await mount()
    fireEvent.change(await screen.findByLabelText('URL'), {
      target: { value: 'other.test' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Trace' }))
    expect(
      await screen.findByText('No route answers for other.test.'),
    ).toBeTruthy()
    expect(setupCalls(fetch)).toHaveLength(0)
  })

  it('reports a trace the server cannot explain', async () => {
    stub()
    await mount()
    fireEvent.change(await screen.findByLabelText('URL'), {
      target: { value: 'app.example.com' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Trace' }))
    expect(
      await screen.findByText('The server could not explain this request.'),
    ).toBeTruthy()
  })

  it('offers first steps, add actions and trace when there are no routes', async () => {
    stub({
      'GET /api/v1/network/proxy': () => jsonResponse({ domains: [] }),
      'GET /api/v1/system/proxy-integration': () => jsonResponse({}, 404),
    })
    await mount()
    expect(await screen.findByText('Set up your first route')).toBeTruthy()
    expect(screen.getByLabelText('URL')).toBeTruthy()
    // One add action per ghost destination slot on the map.
    const slot = screen.getByRole('button', { name: /^Outside site/ })
    fireEvent.click(slot)
    expect(await screen.findByRole('dialog')).toBeTruthy()
  })

  it('stays quiet when the server has no proxy setup', async () => {
    stub({
      'GET /api/v1/system/proxy-integration': () => jsonResponse({}, 404),
    })
    await mount()
    expect(
      await screen.findByText(/does not offer proxy setup yet/),
    ).toBeTruthy()
  })

  it('offers a retry when reading the proxy setup fails', async () => {
    stub({
      'GET /api/v1/system/proxy-integration': () => jsonResponse({}, 500),
    })
    await mount()
    expect(
      await screen.findByText('Could not read the proxy setup.'),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeTruthy()
  })

  it('applies only after the changes were shown and confirmed', async () => {
    const fetch = stub({
      // Not applied yet, so the flow starts at Detect.
      'GET /api/v1/system/proxy-integration': () =>
        jsonResponse(
          proxyIntegration({
            provider: 'embedded',
            domains: [proxyDomain()],
          }),
        ),
      'POST /api/v1/system/proxy-integration/setup': () =>
        jsonResponse({
          dry_run: true,
          changes: ['write levelrail-app.example.com.yml'],
        }),
    })
    await mount()
    const section = await screen.findByRole('region', {
      name: 'Proxy in front',
    })
    fireEvent.click(
      await within(section).findByRole('button', { name: /^Traefik/ }),
    )
    const show = await screen.findByRole('button', { name: 'Show changes' })
    const apply = screen.getByRole('button', { name: /apply/i })
    expect(apply).toHaveProperty('disabled', true)
    await waitFor(() => expect(show).toHaveProperty('disabled', false))
    fireEvent.click(show)
    expect(
      await screen.findByText(/write levelrail-app\.example\.com\.yml/),
    ).toBeTruthy()
    await waitFor(() => expect(apply).toHaveProperty('disabled', false))
    fireEvent.click(apply)
    // The setup modal is hidden behind the confirm, so ask for it by name.
    expect(
      await screen.findByRole('dialog', {
        name: /write routes to your proxy/i,
      }),
    ).toBeTruthy()
    const bodies = setupCalls(fetch).map(([, init]) => init?.body as string)
    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toContain('"confirm":false')
  })

  const standalone = (over: Record<string, unknown> = {}) => ({
    domain: 'out.example.com',
    target: 'https://up.test',
    target_url: 'https://up.test',
    ...over,
  })
  const withRecord = (over: Record<string, () => Response> = {}) =>
    stub({
      'GET /api/v1/network/proxy': () => jsonResponse({ domains: [] }),
      'GET /api/v1/system/proxy-integration': () => jsonResponse({}, 404),
      'GET /api/v1/domains/standalone': () => jsonResponse([standalone()]),
      ...over,
    })
  const deletes = (fetch: ReturnType<typeof stub>) =>
    fetch.mock.calls.filter(([, init]) => init?.method === 'DELETE')

  it('lists an unreachable app route as a problem with its next step', async () => {
    stub({
      'GET /api/v1/network/proxy': () =>
        jsonResponse({ domains: [{ ...net, reachable: false }] }),
    })
    await mount()
    const problems = await screen.findByRole('region', {
      name: 'Needs attention',
    })
    expect(within(problems).getByText('app.example.com')).toBeTruthy()
    expect(within(problems).getAllByRole('button').length).toBeGreaterThan(0)
  })

  it('removes a route only after the dialog showed it and was confirmed', async () => {
    const fetch = withRecord({
      'DELETE /api/v1/domains/standalone/out.example.com': () =>
        jsonResponse({}),
    })
    await mount()
    const open = async () => {
      fireEvent.click(
        await screen.findByRole('button', {
          name: 'Actions for out.example.com',
        }),
      )
      fireEvent.click(await screen.findByRole('menuitem', { name: 'Remove' }))
      return screen.findByRole('dialog')
    }
    const first = await open()
    expect(within(first).getByText('https://up.test')).toBeTruthy()
    fireEvent.click(within(first).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(deletes(fetch)).toHaveLength(0)

    const dialog = await open()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }))
    expect(
      await within(dialog).findByText('out.example.com was removed.'),
    ).toBeTruthy()
    expect(deletes(fetch)).toHaveLength(1)
  })

  const fillAddRoute = async () => {
    fireEvent.click(
      (await screen.findAllByRole('button', { name: 'Add route' }))[0]!,
    )
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Hostname'), {
      target: { value: 'new.example.com' },
    })
    const next = within(dialog).getByRole('button', { name: 'Next' })
    await waitFor(() => expect(next).toHaveProperty('disabled', false))
    fireEvent.click(next)
    fireEvent.click(within(dialog).getByRole('radio', { name: /url/i }))
    fireEvent.change(within(dialog).getByRole('textbox'), {
      target: { value: 'https://up.test' },
    })
    return dialog
  }

  it('names a bad hostname on the address step', async () => {
    withRecord({
      'POST /api/v1/domains/standalone/validate': () =>
        jsonResponse({
          domain_error: 'that is not a hostname',
          assessment: {},
        }),
    })
    await mount()
    fireEvent.click(
      (await screen.findAllByRole('button', { name: 'Add route' }))[0]!,
    )
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Hostname'), {
      target: { value: 'bad host' },
    })
    expect(
      await within(dialog).findByText('that is not a hostname'),
    ).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: 'Next' })).toHaveProperty(
      'disabled',
      true,
    )
  })

  it('does not let a rejected destination be saved', async () => {
    const fetch = withRecord({
      'POST /api/v1/domains/standalone/validate': () =>
        jsonResponse({
          target_error: 'private address is not allowed',
          assessment: {},
        }),
    })
    await mount()
    const dialog = await fillAddRoute()
    expect(
      await within(dialog).findByText('private address is not allowed'),
    ).toBeTruthy()
    expect(within(dialog).getByRole('button', { name: 'Next' })).toHaveProperty(
      'disabled',
      true,
    )
    expect(
      setupCalls(fetch).filter(([url]) =>
        String(url).endsWith('/domains/standalone'),
      ),
    ).toHaveLength(0)
  })

  it('keeps Next off until the typed destination has been checked', async () => {
    let answer: (r: Response) => void = () => {}
    const fetch = withRecord()
    const base = fetch.getMockImplementation()!
    fetch.mockImplementation((...args) =>
      String(args[0]).endsWith('/standalone/validate') &&
      (args[1]?.body as string | undefined)?.includes('up.test')
        ? new Promise<Response>((resolve) => (answer = resolve))
        : base(...args),
    )
    await mount()
    const dialog = await fillAddRoute()
    const next = within(dialog).getByRole('button', { name: 'Next' })
    expect(next).toHaveProperty('disabled', true)
    await within(dialog).findByText('Checking the destination...')
    await waitFor(() =>
      expect(
        fetch.mock.calls.some(([u]) => String(u).endsWith('/validate')),
      ).toBe(true),
    )
    answer(jsonResponse({ target_error: 'no such host', assessment: {} }))
    await within(dialog).findByText('no such host')
    expect(next).toHaveProperty('disabled', true)
  })

  it('holds a risky destination until it is confirmed', async () => {
    withRecord({
      'POST /api/v1/domains/standalone/validate': () =>
        jsonResponse({
          target_url: 'https://up.test',
          assessment: { needs_confirmation: ['Points at a private address.'] },
        }),
    })
    await mount()
    const dialog = await fillAddRoute()
    const next = within(dialog).getByRole('button', { name: 'Next' })
    await waitFor(() => expect(next).toHaveProperty('disabled', false))
    fireEvent.click(next)
    const save = await within(dialog).findByRole('button', {
      name: 'Save route',
    })
    const confirm = await within(dialog).findByRole('checkbox')
    expect(within(dialog).getByText(/ --confirm$/)).toBeTruthy()
    expect(save).toHaveProperty('disabled', true)
    fireEvent.click(confirm)
    await waitFor(() => expect(save).toHaveProperty('disabled', false))
  })

  it('does not call routes healthy when some were never checked', async () => {
    withRecord()
    await mount()
    expect(
      await screen.findByText('No problems found. Not checked yet: 1.'),
    ).toBeTruthy()
  })

  it('shows the target an edit would replace', async () => {
    withRecord()
    await mount()
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Actions for out.example.com',
      }),
    )
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Edit' }))
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByText(/Current target: https:\/\/up\.test/),
    ).toBeTruthy()
  })

  it('says why a direct route has no recorded requests', async () => {
    withRecord({
      'GET /api/v1/logs/access': () => jsonResponse({ records: [] }),
    })
    await mount()
    expect(await screen.findByText(/Only app routes are recorded/)).toBeTruthy()
    fireEvent.click(
      screen.getByRole('button', { name: 'Actions for out.example.com' }),
    )
    await screen.findByRole('menuitem', { name: 'Edit' })
    expect(screen.queryByRole('menuitem', { name: 'View requests' })).toBeNull()
  })
})
