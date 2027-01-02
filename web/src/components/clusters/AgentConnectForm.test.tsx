import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { AgentStatus } from './AgentStatus'
import { ConnectClusterForm } from './ConnectClusterForm'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'clusters'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

const TOKEN = 'JOIN-TOKEN-SECRET-123'
const MANIFEST = `apiVersion: v1\nkind: Secret\nstringData:\n  token: ${TOKEN}\n`

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function stub(agentOn: boolean, connect: () => Response) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    if (url.startsWith('/api/v1/settings/runtime')) {
      return Promise.resolve(
        json(200, {
          settings: [{ key: 'k8s.cluster_agent_enabled', value: agentOn }],
          restart: {},
        }),
      )
    }
    if (init?.method === 'POST') return Promise.resolve(connect())
    return Promise.resolve(json(200, { clusters: [] }))
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderForm() {
  const client = createTestQueryClient()
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <ConnectClusterForm existing={[]} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return client
}

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('radio', { name: 'Behind a firewall' }))
  await user.type(screen.getByLabelText('Name'), 'edge')
  await user.type(screen.getByLabelText('Namespaces'), 'apps, staging')
  await user.click(screen.getByRole('checkbox', { name: /read-only lists/ }))
  await user.type(
    screen.getByLabelText('Control plane address'),
    'lr.test:7443',
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AgentConnectForm', () => {
  it('sends kind agent, shows the manifest once and discards it on close', async () => {
    const fetchMock = stub(true, () =>
      json(201, {
        name: 'edge',
        kind: 'agent',
        manifest: MANIFEST,
        join_token_expires_at: '2030-01-01T00:00:00Z',
      }),
    )
    const user = userEvent.setup()
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    const client = renderForm()
    await fill(user)
    expect(screen.getByText('Beta')).toBeInTheDocument()
    expect(screen.getByRole('note')).toHaveTextContent(/not published yet/)
    await user.click(
      screen.getByRole('button', { name: 'Create install manifest' }),
    )

    expect(await screen.findByText(/shown only once/)).toBeVisible()
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    const body: unknown = JSON.parse(
      typeof post?.[1]?.body === 'string' ? post[1].body : '{}',
    )
    expect(body).toEqual({
      name: 'edge',
      kind: 'agent',
      namespaces: ['apps', 'staging'],
      cluster_read: true,
      control_plane_addr: 'lr.test:7443',
    })
    expect(document.body.textContent).toContain(
      'kubectl apply -f edge-agent.yaml',
    )

    const [copyManifest] = screen.getAllByRole('button', { name: 'Copy' })
    if (copyManifest) await user.click(copyManifest)
    expect(writeText).toHaveBeenCalledWith(MANIFEST)

    await waitFor(() => {
      expect(client.getMutationCache().getAll()).toHaveLength(0)
    })
    const cached = JSON.stringify(
      client
        .getQueryCache()
        .getAll()
        .map((q) => [q.queryKey, q.state.data]),
    )
    expect(cached).not.toContain(TOKEN)

    await user.click(
      screen.getByRole('button', { name: 'Done, discard the manifest' }),
    )
    expect(screen.queryByText(/shown only once/)).toBeNull()
    expect(document.body.textContent).not.toContain(TOKEN)
  })

  it('explains k8s_agent_image_unset with a settings link', async () => {
    stub(true, () =>
      json(409, { error: 'no image', code: 'k8s_agent_image_unset' }),
    )
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(
      screen.getByRole('button', { name: 'Create install manifest' }),
    )
    expect(
      await screen.findByText(/No cluster agent image is configured/),
    ).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Open Runtime settings' }),
    ).toHaveAttribute('href', '/settings/security-runtime')
  })

  it('blocks submit with a settings link while the setting is off', async () => {
    stub(false, () => json(500, {}))
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    expect(
      await screen.findByText(/Agent clusters are turned off/),
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Create install manifest' }),
    ).toBeDisabled()
  })
})

describe('taken cluster name', () => {
  it('marks the name field invalid', async () => {
    stub(true, () => json(200, {}))
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <ConnectClusterForm existing={['edge']} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await user.type(screen.getByLabelText('Name'), 'edge')
    expect(screen.getByLabelText('Name')).toHaveAttribute(
      'aria-invalid',
      'true',
    )
  })
})

describe('AgentStatus', () => {
  const base = {
    server_version: '',
    node_count: 0,
    nodes_ready: 0,
    ready_ratio: 0,
    healthy: false,
  }

  it('shows a connected agent with its version', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <AgentStatus
          health={{
            ...base,
            agent_connected: true,
            agent_version: 'v1.6.0',
            agent_last_seen: new Date().toISOString(),
            relay_class: 'ok',
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText('Connected')).toBeVisible()
    expect(screen.getByText('v1.6.0')).toBeVisible()
  })

  it('maps agent_offline to a friendly message', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <AgentStatus
          health={{
            ...base,
            agent_connected: false,
            relay_class: 'agent_offline',
          }}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText('Not connected')).toBeVisible()
    expect(
      screen.getByText(/The agent for this cluster is not connected/),
    ).toBeVisible()
  })
})
