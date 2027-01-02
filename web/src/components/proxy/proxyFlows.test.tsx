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

const SETUP = 'POST /api/v1/system/proxy-integration/setup'

function stub(
  integration: Parameters<typeof proxyIntegration>[0],
  over: Record<string, () => Response> = {},
) {
  return stubFetch({
    'GET /api/v1/network/proxy': () => jsonResponse({ domains: [] }),
    'GET /api/v1/users': () =>
      jsonResponse([{ email: 'root', abilities: ['root'] }]),
    'GET /api/v1/domains/standalone': () => jsonResponse([]),
    'GET /api/v1/system/proxy-integration': () =>
      jsonResponse(proxyIntegration(integration)),
    ...over,
  })
}

const writes = (fetch: ReturnType<typeof stub>) =>
  fetch.mock.calls.filter(([, init]) =>
    ['POST', 'PUT'].includes(init?.method ?? ''),
  )

async function open(provider: RegExp) {
  await renderInRouter(
    <ProxyPageView />,
    new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  )
  const section = await screen.findByRole('region', { name: 'Proxy in front' })
  fireEvent.click(
    await within(section).findByRole('button', { name: provider }),
  )
  return screen.findByRole('dialog')
}

const button = (scope: HTMLElement, name: string) =>
  within(scope).getByRole('button', { name })

const press = async (scope: HTMLElement, name: string) => {
  const target = await within(scope).findByRole('button', { name })
  await waitFor(() => expect(target).toHaveProperty('disabled', false))
  fireEvent.click(target)
}

beforeEach(() => setStoredUsername('root'))
afterEach(() => {
  clearStoredUsername()
  vi.unstubAllGlobals()
})

const CHECK = 'POST /api/v1/system/proxy-integration/check'

describe('managed proxy flow', () => {
  it('refuses a relative directory with the reason beside the button', async () => {
    const detected = proxyIntegration().detected
    const fetch = stub({
      provider: 'embedded',
      domains: [proxyDomain()],
      detected: { ...detected, dynamic_dir: '' },
    })
    const dialog = await open(/^Traefik/)
    fireEvent.change(within(dialog).getByRole('textbox'), {
      target: { value: 'conf.d' },
    })
    expect(button(dialog, 'Show changes')).toHaveProperty('disabled', true)
    expect(within(dialog).getAllByText(/absolute path/).length).toBeGreaterThan(
      0,
    )
    expect(writes(fetch)).toHaveLength(0)
  })

  it('keeps apply locked when the preview fails', async () => {
    stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      { [SETUP]: () => jsonResponse({ error: 'directory is read only' }, 409) },
    )
    const dialog = await open(/^Traefik/)
    await press(dialog, 'Show changes')
    expect(
      await within(dialog).findByText(/directory is read only/),
    ).toBeTruthy()
    expect(button(dialog, 'Apply and verify')).toHaveProperty('disabled', true)
  })

  it('asks for a domain before anything else when there is none', async () => {
    stub({ provider: 'embedded', domains: [] })
    const dialog = await open(/^Traefik/)
    expect(within(dialog).getByText(/Add a domain first/)).toBeTruthy()
    expect(
      within(dialog).queryByRole('button', { name: 'Show changes' }),
    ).toBeNull()
  })
})

describe('managed proxy verify', () => {
  it('opens on the applied state instead of Detect', async () => {
    const fetch = stub({
      provider: 'traefik',
      settings: { ...proxyIntegration().settings, integration: 'traefik_file' },
      domains: [proxyDomain({ checked_at: '' })],
    })
    const dialog = await open(/^Traefik/)
    const step = within(dialog)
      .getAllByRole('listitem')
      .find((li) => li.getAttribute('aria-current') === 'step')
    expect(step?.textContent).toMatch(/Verify/)
    expect(button(dialog, 'Verify routes')).toBeTruthy()
    expect(writes(fetch)).toHaveLength(0)
    fireEvent.click(button(dialog, 'Back'))
    expect(button(dialog, 'Show changes')).toBeTruthy()
  })

  it('leaves verify unticked and offers no manual fix when a domain is silent', async () => {
    const silent = [proxyDomain({ reachable: false, last_error: 'refused' })]
    let calls = 0
    stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      {
        // The preview is a dry run, the confirmed apply that follows is not.
        [SETUP]: () =>
          jsonResponse({
            dry_run: calls++ === 0,
            changes: ['write levelrail-app.yml'],
          }),
        'POST /api/v1/system/proxy-integration/verify': () =>
          jsonResponse(proxyIntegration({ domains: silent })),
      },
    )
    const dialog = await open(/^Traefik/)
    await press(dialog, 'Show changes')
    await press(dialog, 'Apply and verify')
    const confirm = await screen.findByRole('dialog', {
      name: /write routes to your proxy/i,
    })
    await press(confirm, 'Write routes')
    const done = await screen.findByRole('dialog', { name: /Traefik/ })
    await press(done, 'Verify routes')
    expect(
      await within(done).findByText(/reads the route files by itself/),
    ).toBeTruthy()
    const step = within(done)
      .getAllByRole('listitem')
      .find((li) => li.getAttribute('aria-current') === 'step')
    expect(step?.textContent).toMatch(/Verify/)
    expect(within(done).queryByText(/reload the proxy/)).toBeNull()
  })
})

describe('manual proxy flow', () => {
  const manual = () =>
    jsonResponse({
      dry_run: true,
      changes: [],
      snippet: 'reverse_proxy host.docker.internal:8088',
    })

  it('hands over config with the address the other server can reach', async () => {
    stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      { [SETUP]: manual },
    )
    const dialog = await open(/^Caddy \(external\)/)
    fireEvent.click(
      within(dialog).getByRole('radio', { name: 'On another server' }),
    )
    expect(button(dialog, 'Show config')).toHaveProperty('disabled', true)
    fireEvent.change(within(dialog).getByRole('textbox'), {
      target: { value: '10.0.0.5' },
    })
    await press(dialog, 'Show config')
    expect(
      await within(dialog).findByText(/reverse_proxy 10\.0\.0\.5:8088/),
    ).toBeTruthy()
    expect(within(dialog).getByText('/etc/caddy/Caddyfile')).toBeTruthy()
  })

  it('starts on the first step', async () => {
    stub({ provider: 'embedded', domains: [proxyDomain()] })
    const dialog = await open(/^Caddy \(external\)/)
    const step = within(dialog)
      .getAllByRole('listitem')
      .find((li) => li.getAttribute('aria-current') === 'step')
    expect(step?.textContent).toMatch(/Where it runs/)
  })

  it('says why there is no config when the server has no address', async () => {
    stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      {
        [SETUP]: () =>
          jsonResponse({ error: 'upstream_unreachable: address unknown' }, 409),
      },
    )
    const dialog = await open(/^Caddy \(external\)/)
    await press(dialog, 'Show config')
    expect(await within(dialog).findByText('No config yet')).toBeTruthy()
    expect(
      within(dialog).queryByRole('button', { name: 'Check it now' }),
    ).toBeNull()
  })

  it('says why the proxy does not reach the server', async () => {
    const fetch = stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      {
        [CHECK]: () =>
          jsonResponse({
            ok: false,
            code: 'connection_refused',
            message: 'Nothing is listening on 127.0.0.1:443.',
          }),
        [SETUP]: manual,
      },
    )
    const dialog = await open(/^Caddy \(external\)/)
    await press(dialog, 'Show config')
    await press(dialog, 'Check it now')
    expect(await within(dialog).findByText(/Nothing is listening/)).toBeTruthy()
    const body = writes(fetch)
      .map(([, init]) => init?.body as string)
      .find((b) => b.includes('address'))
    expect(JSON.parse(body ?? '{}')).toEqual({
      provider: 'caddy',
      address: '127.0.0.1',
    })
  })

  it('offers to trust the proxy when the check finds a redirect loop', async () => {
    const put = 'PUT /api/v1/settings/ingress'
    let trusted = false
    const fetch = stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      {
        [CHECK]: () =>
          jsonResponse(
            trusted
              ? { ok: true, message: 'web.example.com answers.' }
              : { ok: false, code: 'redirect_loop', message: 'It loops.' },
          ),
        [put]: () => {
          trusted = true
          return jsonResponse({ tls_terminated_upstream: true })
        },
        [SETUP]: manual,
      },
    )
    const dialog = await open(/^Caddy \(external\)/)
    await press(dialog, 'Show config')
    await press(dialog, 'Check it now')
    expect(await within(dialog).findByText(/off now, on after/)).toBeTruthy()
    expect(writes(fetch).some(([url]) => String(url).includes('ingress'))).toBe(
      false,
    )
    await press(dialog, 'Turn off HTTPS for all domains and check again')
    expect(
      await within(dialog).findByText('Passed and saved as in use'),
    ).toBeTruthy()
    const sent = writes(fetch).find(([url]) => String(url).includes('ingress'))
    expect(sent?.[1]?.body as string).toBe('{"tls_terminated_upstream":true}')
  })

  it('shows a passed check as saved', async () => {
    stub(
      { provider: 'embedded', domains: [proxyDomain()] },
      {
        [CHECK]: () =>
          jsonResponse({ ok: true, message: 'web.example.com answers.' }),
        [SETUP]: manual,
      },
    )
    const dialog = await open(/^Caddy \(external\)/)
    await press(dialog, 'Show config')
    await press(dialog, 'Check it now')
    expect(
      await within(dialog).findByText('Passed and saved as in use'),
    ).toBeTruthy()
  })
})

describe('built-in flow', () => {
  it('shows what stops before switching back', async () => {
    const fetch = stub({ provider: 'traefik', domains: [proxyDomain()] })
    const dialog = await open(/^Built-in/)
    expect(within(dialog).getByText('/etc/traefik/dynamic')).toBeTruthy()
    expect(writes(fetch)).toHaveLength(0)
  })
})
