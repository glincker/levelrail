import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import capacityEn from '../../locales/en/nodeCapacity.json'
import nodesEn from '../../locales/en/nodes.json'
import { NodeCapacityCard } from './NodeCapacityCard'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes', 'nodeCapacity'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn, nodeCapacity: capacityEn } },
  interpolation: { escapeValue: false },
})

const band = { warn: 20, critical: 10 }
const capacity = {
  node_id: 'n1',
  local: true,
  has_reading: false,
  status: {
    metrics: [],
    worst: 'ok',
    thresholds: {
      disk_free_pct: band,
      inodes_free_pct: band,
      memory_available_pct: band,
      swap_used_pct: band,
    },
  },
  settings: { auto_clean: false },
  cleanup_supported: false,
}

const run = (id: string, day: number) => ({
  id,
  started_at: `2026-01-0${day}T00:00:00Z`,
  trigger: 'manual',
  actor: 'a',
  freed_bytes: 0,
  classes: [],
  error: `boom-${id}`,
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('NodeCapacityCard', () => {
  it('shows limits state and the latest run, with buttons for more', async () => {
    vi.stubGlobal('fetch', (url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('cleanup-runs')
              ? [run('old', 1), run('new', 2)]
              : capacity,
          ),
        ),
      ),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <NodeCapacityCard nodeId="n1" />
      </QueryClientProvider>,
    )

    expect(await screen.findByText(/boom-new/)).toBeTruthy()
    expect(screen.queryByText(/boom-old/)).toBeNull()
    expect(screen.getByText(/Disk warns at 20% free/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Edit limits' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Show history' }))
    expect(screen.getByText(/boom-old/)).toBeTruthy()
  })
})
