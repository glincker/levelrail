import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import network from '../../locales/en/network.json'
import runtimeSettings from '../../locales/en/runtimeSettings.json'
import settingsSections from '../../locales/en/settingsSections.json'
import { MultiServerSection } from './MultiServerSection'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settingsSections', 'network', 'runtimeSettings'],
  resources: { en: { settingsSections, network, runtimeSettings } },
  interpolation: { escapeValue: false },
})

const mesh = {
  configured: true,
  effective: true,
  source: 'env',
  env_var: 'APP_MESH_ENABLED',
  restart_required: false,
  remote_nodes: 1,
  agent_addr: 'cp.example.test:8443',
  checks: [],
  can_enable: true,
}

const bodies: Record<string, unknown> = {
  '/api/v1/mesh/settings': mesh,
  '/api/v1/nodes': [
    { id: 'local', name: 'control', is_local: true },
    { id: 'n1', name: 'worker-1', is_local: false },
  ],
  '/api/v1/nodes/n1/failure': {
    node_id: 'n1',
    mode: 'notify',
    policy: { node_id: 'n1', mode: '', grace_seconds: 90 },
  },
  '/api/v1/settings/runtime': {
    settings: [
      {
        key: 'node_move.safety_copy_retention_days',
        category: 'deploys',
        kind: 'int',
        title: 'Days to keep earlier data',
        description: 'How long.',
        default: 0,
        value: 7,
        source: 'env',
        env: 'APP_NODE_MOVE_SAFETY_COPY_RETENTION_DAYS',
        apply: 'live',
        risk: 'normal',
        onboarding: false,
        pending_restart: false,
      },
    ],
  },
}

function setup() {
  const writes: { url: string; body: unknown }[] = []
  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const url = input.split('?')[0] ?? input
    if (init?.method === 'PUT') {
      writes.push({ url, body: JSON.parse(init.body as string) })
    }
    const body = url.endsWith('/failure-policy')
      ? bodies['/api/v1/nodes/n1/failure']
      : bodies[url]
    return Promise.resolve(
      new Response(JSON.stringify(body ?? []), {
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <MultiServerSection />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return writes
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MultiServerSection', () => {
  it('reads current values and labels env seeded ones', async () => {
    setup()
    expect(await screen.findByDisplayValue('cp.example.test')).toBeTruthy()
    expect(screen.getByText('Set by APP_MESH_ENABLED')).toBeTruthy()
    expect(await screen.findByDisplayValue('7')).toBeTruthy()
    expect(
      screen.getByText(runtimeSettings.source.env, { exact: true }),
    ).toBeTruthy()
    expect(await screen.findByText(/APP_NODE_FAILURE_MODE/)).toBeTruthy()
    expect(screen.queryByRole('option', { name: 'control' })).toBeNull()
  })

  it('saves the agent address and the failure policy', async () => {
    const writes = setup()
    const host = await screen.findByDisplayValue('cp.example.test')
    fireEvent.change(host, { target: { value: 'new.example.test' } })
    fireEvent.submit(host.closest('form') as HTMLFormElement)
    fireEvent.change(await screen.findByLabelText('Failure policy'), {
      target: { value: 'auto' },
    })
    await waitFor(() => {
      expect(writes).toEqual(
        expect.arrayContaining([
          {
            url: '/api/v1/mesh/settings',
            body: { agent_host: 'new.example.test' },
          },
          {
            url: '/api/v1/nodes/n1/failure-policy',
            body: { mode: 'auto', grace_seconds: 90 },
          },
        ]),
      )
    })
  })
})
