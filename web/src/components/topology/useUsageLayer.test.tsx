import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, renderHook, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { createTestQueryClient } from '../../test/testQueryClient'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasNode } from './InfraCanvasNode'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import {
  PRESSURE_CRITICAL_PERCENT,
  PRESSURE_WARN_PERCENT,
} from '../nodes/pressureLevels'
import { InfraCanvasLayersMenu } from './InfraCanvasLayersMenu'
import { defaultLayerState } from '../../lib/canvasLayers'
import {
  COST_CRITICAL_SHARE_PERCENT,
  COST_WARN_SHARE_PERCENT,
  ERROR_CRITICAL_PERCENT,
  USAGE_POLL_MS,
  usageLevel,
  useUsageLevels,
  usagePercent,
  usagePollInterval,
  type UsageMode,
} from './useUsageLayer'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const rows = [
  { name: 'hot', cpu_percent: PRESSURE_CRITICAL_PERCENT + 1 },
  { name: 'warm', cpu_percent: PRESSURE_WARN_PERCENT },
  {
    name: 'mem',
    memory_usage_bytes: PRESSURE_WARN_PERCENT,
    memory_limit_bytes: 100,
  },
  { name: 'cool', cpu_percent: 5 },
]

function mockFetch() {
  const fn = vi.fn(() => Promise.resolve(new Response(JSON.stringify(rows))))
  vi.stubGlobal('fetch', fn)
  return fn
}

function wrap({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={createTestQueryClient()}>
      {children}
    </QueryClientProvider>
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('usage thresholds', () => {
  it('maps percent to the shared pressure steps', () => {
    expect(usageLevel(PRESSURE_CRITICAL_PERCENT)).toBe('critical')
    expect(usageLevel(PRESSURE_WARN_PERCENT)).toBe('warn')
    expect(usageLevel(PRESSURE_WARN_PERCENT - 1)).toBeNull()
    expect(usageLevel(null)).toBeNull()
    expect(
      usagePercent({ name: 'x', memory_usage_bytes: 5 }, 'memory'),
    ).toBeNull()
  })

  it('pauses polling while the tab is hidden', () => {
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    expect(usagePollInterval()).toBe(false)
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    expect(usagePollInterval()).toBe(USAGE_POLL_MS)
  })
})

describe('useUsageLevels', () => {
  it('uses one request for many cards and only tints visible ones', async () => {
    const fetchFn = mockFetch()
    const names = [
      'app:hot',
      'app:warm',
      'app:cool',
      ...Array.from({ length: 50 }, (_, i) => `app:a${i}`),
    ]
    const { result } = renderHook(() => useUsageLevels('cpu', names), {
      wrapper: wrap,
    })
    await waitFor(() => expect(result.current.size).toBe(2))
    expect(result.current.get('app:hot')).toBe('critical')
    expect(result.current.get('app:warm')).toBe('warn')
    expect(result.current.has('app:mem')).toBe(false)
    expect(fetchFn).toHaveBeenCalledTimes(1)
  })

  it('does not fetch when the layer is off or no app is visible', async () => {
    const fetchFn = mockFetch()
    const off: UsageMode = 'off'
    renderHook(() => useUsageLevels(off, ['app:hot']), { wrapper: wrap })
    renderHook(() => useUsageLevels('cpu', []), { wrapper: wrap })
    await new Promise((r) => setTimeout(r, 20))
    expect(fetchFn).not.toHaveBeenCalled()
  })
})

describe('map lenses', () => {
  const cards = ['app:big', 'app:idle', 'app:unknown', 'database:db']
  const bodies: Record<string, unknown> = {
    '/api/v1/usage/report': {
      configured: true,
      totals: { total: 100 },
      resources: [
        { kind: 'app', name: 'big', total: COST_CRITICAL_SHARE_PERCENT },
        { kind: 'database', name: 'db', total: COST_WARN_SHARE_PERCENT },
        { kind: 'app', name: 'idle', total: 0 },
      ],
    },
    '/api/v1/apps-metrics': [
      {
        name: 'big',
        has_traffic: true,
        error_rate_5xx: ERROR_CRITICAL_PERCENT / 100,
      },
      { name: 'idle', has_traffic: false, error_rate_5xx: 1 },
    ],
    '/api/v1/backups/health': {
      resources: [
        {
          kind: 'database',
          resource_name: 'db',
          state: 'ok',
          last_backup: { at: new Date().toISOString(), status: 'succeeded' },
        },
      ],
      targets: [],
    },
  }

  it.each([
    ['cost', '/api/v1/usage', { 'app:big': 'critical', 'database:db': 'warn' }],
    ['errors', '/api/v1/apps-metrics', { 'app:big': 'critical' }],
    ['backups', '/api/v1/backups/health', { 'database:db': 'ok' }],
  ] as const)('tints %s from one request', async (mode, path, want) => {
    const fetchFn = vi.fn((url: string) =>
      Promise.resolve(
        new Response(JSON.stringify(bodies[url.split('?')[0] ?? ''])),
      ),
    )
    vi.stubGlobal('fetch', fetchFn)
    const { result } = renderHook(() => useUsageLevels(mode, cards), {
      wrapper: wrap,
    })
    await waitFor(() => expect(result.current.size).toBeGreaterThan(0))
    expect(Object.fromEntries(result.current)).toEqual(want)
    expect(fetchFn).toHaveBeenCalledTimes(1)
    expect(fetchFn.mock.calls[0]?.[0]).toContain(path)
  })

  it('shows a legend for the active lens', async () => {
    renderWithQueryI18n(
      <InfraCanvasLayersMenu
        state={defaultLayerState()}
        showEmpty={false}
        present={new Set()}
        onToggle={() => undefined}
        onShowEmpty={() => undefined}
        usageMode="backups"
        onUsageMode={() => undefined}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Layers' }))
    expect(await screen.findByText('Backup failed')).toBeTruthy()
    expect(screen.getByRole('radio', { name: 'Cost' })).toBeTruthy()
  })
})

describe('card render cost at 300 nodes', () => {
  const nodes = Array.from({ length: 300 }, (_, i) => ({
    id: `app:a${i}`,
    kind: 'app',
    label: `a${i}`,
  })) as ProjectTopologyNode[]
  const noop = () => undefined
  const list = (pressure?: 'warn' | 'critical') =>
    nodes.map((n, i) => (
      <InfraCanvasNode
        key={n.id}
        node={n}
        position={{ x: i * 10, y: 0 }}
        health="healthy"
        scale={1}
        selected={false}
        onSelect={noop}
        onMove={noop}
        onMoveEnd={noop}
        pressure={pressure}
      />
    ))

  it('reports render time with the layer off and on', () => {
    const time = (p?: 'warn' | 'critical') => {
      const t0 = performance.now()
      const r = renderWithQueryI18n(<>{list(p)}</>)
      const ms = performance.now() - t0
      r.unmount()
      return ms
    }
    time()
    const off = time()
    const on = time('critical')
    process.stdout.write(
      `usage-layer 300 cards off=${off.toFixed(0)}ms on=${on.toFixed(0)}ms\n`,
    )
    expect(on).toBeLessThan(off * 3 + 200)
  })
})
