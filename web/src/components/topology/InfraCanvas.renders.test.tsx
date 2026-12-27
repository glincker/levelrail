import { act, cleanup, fireEvent } from '@testing-library/react'
import { captureOwnerStack, useEffect, useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { makeTopology } from '../../lib/__fixtures__/topologyFixture'
import type { ProjectTopologyGraph } from '../../types/projectTopology'
import { InfraCanvas } from './InfraCanvas'

const api = vi.hoisted(() => ({ fetch: vi.fn() }))
const glyph = vi.hoisted(() => ({ draws: 0 }))
vi.mock('./InfraCanvasGlyph', async (orig) => ({
  ...(await orig<typeof import('./InfraCanvasGlyph')>()),
  NodeGlyph: () => {
    // Only canvas cards count; the inspector's dependents list draws glyphs too.
    if (captureOwnerStack()?.includes('InfraCanvasNodeBase')) glyph.draws += 1
    return null
  },
}))
vi.mock('../../queries/canvasLayout', () => ({
  fetchCanvasLayout: api.fetch,
  patchCanvasLayout: vi.fn().mockResolvedValue(undefined),
  deleteCanvasLayout: vi.fn().mockResolvedValue(undefined),
}))
vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  useRouter: () => ({ navigate: vi.fn(), buildLocation: () => ({ href: '' }) }),
  useNavigate: () => vi.fn(),
}))

// Card renders allowed after one change, whatever the node count (before the fix every mounted card, 160 of 200; after: only the changed one).
const MAX_RENDERS_SELECT = 1
const MAX_RENDERS_HOVER = 0
const MAX_RENDERS_TICK = 1

beforeEach(() => {
  api.fetch.mockResolvedValue({})
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.stubGlobal('matchMedia', (q: string) => ({
    matches: false,
    media: q,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
  }))
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1440)
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(900)
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const feed = {
  push: undefined as ((g: ProjectTopologyGraph) => void) | undefined,
}

// Holds the graph in state so a live data tick can swap it without remounting.
function Host({ first }: { first: ProjectTopologyGraph }) {
  const [g, setG] = useState(first)
  useEffect(() => {
    feed.push = setG
  }, [])
  return <InfraCanvas projectId="p1" graph={g} mapMode="locked" />
}

async function settle() {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 120))
  })
}

async function measure(n: number) {
  const g = makeTopology(n)
  const view = renderWithQueryI18n(<Host first={g} />)
  await settle()
  const cards = view.container.querySelectorAll('[data-node-id]')
  const mounted = cards.length
  const target = view.container.querySelector<HTMLElement>(
    '[data-node-id="app:a1"] button, button[data-node-id="app:a1"]',
  )
  if (!target) throw new Error('target card not mounted')
  target.setPointerCapture = vi.fn()
  target.hasPointerCapture = () => false
  const count = async (act1: () => void | Promise<void>) => {
    const before = glyph.draws
    await act(async () => {
      await act1()
    })
    return glyph.draws - before
  }
  const hover = await count(() => {
    fireEvent.pointerEnter(target)
    fireEvent.mouseEnter(target)
    fireEvent.pointerOver(target)
  })
  const select = await count(() => {
    fireEvent.pointerDown(target, { button: 0, clientX: 5, clientY: 5 })
    fireEvent.pointerUp(target, { button: 0, clientX: 5, clientY: 5 })
  })
  const next: ProjectTopologyGraph = {
    ...g,
    nodes: g.nodes.map((nd) =>
      nd.id === 'app:a2'
        ? {
            ...nd,
            status: { label: 'failed', variant: 'destructive' as const },
          }
        : nd,
    ),
  }
  const tick = await count(() => {
    feed.push?.(next)
  })
  return { mounted, hover, select, tick }
}

describe('InfraCanvas render discipline', () => {
  it('one change re-renders a bounded number of cards at any size', async () => {
    const small = await measure(50)
    cleanup()
    const large = await measure(200)
    expect(large.mounted).toBeGreaterThan(small.mounted)
    for (const r of [small, large]) {
      expect(r.hover).toBeLessThanOrEqual(MAX_RENDERS_HOVER)
      expect(r.select).toBeLessThanOrEqual(MAX_RENDERS_SELECT)
      expect(r.tick).toBeLessThanOrEqual(MAX_RENDERS_TICK)
    }
    // Proves the counter still sees cards.
    expect(small.select).toBe(1)
    expect(large.select).toBeLessThanOrEqual(small.select)
    expect(large.tick).toBeLessThanOrEqual(small.tick)
  })
})
