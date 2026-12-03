import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DefaultAppCard } from './DefaultAppCard'
import { DashboardIpCard } from './DashboardIpCard'
import ProxyChoicesBody from '../proxy/ProxyChoicesBody'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const off = {
  app: '',
  source: 'default',
  routed: false,
  verified: true,
  reason: '',
  plain_http: false,
  urls: [],
  notes: [],
}

function setting(key: string, value: string) {
  return {
    key,
    category: 'networking',
    kind: 'string',
    title: key,
    description: key,
    default: value,
    value,
    source: 'default',
    env: '',
    apply: 'live',
    risk: 'normal',
    onboarding: false,
    pending_restart: false,
  }
}

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function stub(route: (url: string, init?: RequestInit) => Response) {
  const fn = vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
    Promise.resolve(route(input as string, init)),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

const base = (url: string) => {
  if (url.startsWith('/api/v1/apps')) return json([{ name: 'web' }])
  if (url.startsWith('/api/v1/settings/runtime')) {
    return json({
      settings: [setting('ingress.ip_hosting', 'off')],
      restart: { supported: false, pending_restart: false },
    })
  }
  return json(off)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DefaultAppCard', () => {
  it('confirms the exposure and reports a restored value', async () => {
    const fn = stub((url, init) =>
      init?.method === 'PUT'
        ? json(
            {
              error: 'default app not changed, the previous value was restored',
              code: 'default_app_not_applied',
            },
            409,
          )
        : base(url),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<DefaultAppCard />)
    await screen.findByRole('option', { name: 'web' })
    await user.click(screen.getByRole('button', { name: 'Set default app' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('session cookie')
    await user.click(within(dialog).getByRole('button', { name: 'Expose app' }))
    expect(
      await screen.findByText('Not changed: the previous value was restored'),
    ).toBeInTheDocument()
    const put = fn.mock.calls.find(([, i]) => i?.method === 'PUT')
    expect(put?.[1]?.body).toBe(
      JSON.stringify({ app: 'web', confirm_weakening: true }),
    )
  })
})

describe('DashboardIpCard', () => {
  it('explains that there is no CA to export yet', async () => {
    stub((url) =>
      url.endsWith('/ca-root') ? json({ error: 'no root' }, 404) : base(url),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<DashboardIpCard />)
    await user.click(
      await screen.findByRole('button', { name: 'Show certificate' }),
    )
    expect(
      await screen.findByText(/No certificate authority to export yet/),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Download certificate' }),
    ).toBeNull()
  })
})

describe('ProxyChoicesBody', () => {
  it('preselects the built-in proxy and asks for the picked steps', async () => {
    const option = (kind: string, title: string) => ({
      kind,
      title,
      recommended: kind === 'builtin',
      selected: kind === 'builtin',
      detected: false,
      https: `${kind} https`,
      deploys: `${kind} deploys`,
      restart_required: kind !== 'builtin',
    })
    const fn = stub((url) => {
      const use = new URL(url, 'http://x').searchParams.get('use')
      return json({
        detected_proxy: '',
        holders: [],
        current: 'builtin',
        options: [
          option('builtin', 'Built-in proxy'),
          option('nginx', 'Your nginx in front'),
        ],
        switch: {
          use,
          restart_required: false,
          commands: [{ run: `run ${use}`, why: `why ${use}` }],
          notes: [],
        },
      })
    })
    const user = userEvent.setup()
    renderWithQueryI18n(<ProxyChoicesBody />)
    expect(
      await screen.findByRole('radio', { name: /Built-in proxy/ }),
    ).toBeChecked()
    expect(screen.getByText('Recommended')).toBeInTheDocument()
    await user.click(screen.getByRole('radio', { name: /nginx/ }))
    expect(await screen.findByText('why nginx')).toBeInTheDocument()
    await waitFor(() => {
      expect(fn.mock.calls.map((c) => c[0] as string)).toContain(
        '/api/v1/system/proxy-options?use=nginx',
      )
    })
  })
})
