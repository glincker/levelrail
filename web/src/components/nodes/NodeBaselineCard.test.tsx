import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import NodeBaselineCard from './NodeBaselineCard'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

const baseline = {
  node_id: 'n1',
  snapshot_at: '2026-01-01T00:00:00Z',
  revision: 'rev-1',
  pending: true,
  sections: [{ section: 'sshd', readable: true, changed: ['file:etc/x'] }],
}

function renderCard() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <NodeBaselineCard nodeId="n1" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('NodeBaselineCard', () => {
  it('lists differences and accepts the shown revision', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(JSON.stringify(baseline))))
    vi.stubGlobal('fetch', fetchMock)
    renderCard()

    expect(await screen.findByText('file:etc/x')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Accept as baseline' }))
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(post?.[0]).toBe('/api/v1/nodes/n1/baseline/accept')
      expect(post?.[1]?.body).toBe(JSON.stringify({ revision: 'rev-1' }))
    })
  })

  it('renders nothing when the caller may not see the baseline', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 403 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderCard()

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByText('Configuration baseline')).toBeNull()
  })
})
