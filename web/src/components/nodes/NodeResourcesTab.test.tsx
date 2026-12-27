import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import databasesEn from '../../locales/en/databases.json'
import nodesEn from '../../locales/en/nodes.json'
import { NodeResourcesTab } from './NodeResourcesTab'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes', 'common', 'databases'],
  defaultNS: 'nodes',
  resources: {
    en: { nodes: nodesEn, common: commonEn, databases: databasesEn },
  },
  interpolation: { escapeValue: false },
})

function mockFetch(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn<typeof fetch>(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(body),
      } as unknown as Response),
    ),
  )
}

function renderTab() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <NodeResourcesTab nodeId="nd_1" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('NodeResourcesTab', () => {
  it('lists an app and a database with kind and size, and previews the drain', async () => {
    mockFetch({
      node_id: 'nd_1',
      resources: [
        {
          kind: 'app',
          name: 'web',
          detail: 'img:1',
          status: 'active',
          health: { label: 'Attention needed', variant: 'destructive' },
          memory_bytes: 536870912,
        },
        {
          kind: 'database',
          name: 'main-db',
          detail: 'postgres 16',
          status: 'active',
          health: { label: 'Reconciling', variant: 'muted' },
          provision_state: 'failed',
        },
      ],
    })
    renderTab()
    expect(await screen.findByText('web')).toBeTruthy()
    expect(screen.getByText('main-db')).toBeTruthy()
    expect(screen.getByText('Attention needed')).toBeTruthy()
    expect(screen.getByText(databasesEn.list.failedToCreate)).toBeTruthy()
    expect(screen.queryByText('Active')).toBeNull()
    expect(screen.getByText('App')).toBeTruthy()
    expect(screen.getByText('Database')).toBeTruthy()
    expect(screen.getByText(/512(\.0)? MiB memory/)).toBeTruthy()
    expect(screen.getAllByRole('tab')).toHaveLength(2)
    fireEvent.click(screen.getByRole('tab', { name: 'Drain preview' }))
    expect(
      await screen.findByText(
        /would move the 1 app\(s\) and 1 database\(s\) you can see/,
      ),
    ).toBeTruthy()
  })

  it('lists the largest reserved memory first', async () => {
    const row = {
      kind: 'app',
      detail: 'img:1',
      status: 'active',
      health: { label: 'Healthy', variant: 'success' },
    }
    mockFetch({
      node_id: 'nd_1',
      resources: [
        { ...row, name: 'small', memory_bytes: 100 },
        { ...row, name: 'big', memory_bytes: 80, replicas: 3 },
      ],
    })
    renderTab()
    const items = await screen.findAllByRole('listitem')
    expect(items[0]?.textContent).toContain('big')
  })

  it('shows an empty state for a node with nothing placed', async () => {
    mockFetch({ node_id: 'nd_1', resources: [] })
    renderTab()
    expect(
      await screen.findByText('Nothing you can see is placed on this node.'),
    ).toBeTruthy()
  })

  it('retries resources that failed to load', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderTab()
    const retry = await screen.findByRole('button', { name: 'Retry' })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
    })
  })
})
