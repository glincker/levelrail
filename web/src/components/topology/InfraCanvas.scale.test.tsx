import { act, cleanup } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { makeTopology } from '../../lib/__fixtures__/topologyFixture'
import { fitViewport, mergePositions } from '../../lib/infraCanvasLayout'
import { InfraCanvas } from './InfraCanvas'

const api = vi.hoisted(() => ({ fetch: vi.fn() }))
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

// Defaults sit at about 2x to 5x the local measure (layout 2 ms, render 400 ms) for CI noise.
const LAYOUT_BUDGET_MS = Number(
  import.meta.env.VITE_TEST_CANVAS_1000_LAYOUT_MS ?? 10,
)
const RENDER_BUDGET_MS = Number(
  import.meta.env.VITE_TEST_CANVAS_1000_RENDER_MS ?? 1000,
)
// The map culls offscreen cards (480 of 1000 measured), so the cap stays below n.
const MOUNTED_CARD_CAP = Number(
  import.meta.env.VITE_TEST_CANVAS_MOUNTED_CAP ?? 700,
)
const MOUNT_CYCLES = 20

beforeEach(() => {
  // Leave performance.now real so the layout and render timings are measurable.
  vi.useFakeTimers({
    toFake: [
      'setTimeout',
      'clearTimeout',
      'setInterval',
      'clearInterval',
      'requestAnimationFrame',
      'cancelAnimationFrame',
    ],
  })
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
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function settle() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(100)
  })
}

describe('InfraCanvas at 1000 nodes', () => {
  it('lays out 1000 nodes in budget and keeps mounted cards bounded', async () => {
    const base = makeTopology(1000)
    // The fixture yields about 1200 edges; chain links lift it to about 1500.
    const apps = base.nodes.filter((n) => n.kind === 'app').slice(0, 301)
    const chain = apps.flatMap((n, i) => {
      const to = apps[i + 1]
      return to ? [{ from: n.id, to: to.id, kind: 'depends_on' as const }] : []
    })
    const g = { nodes: base.nodes, edges: [...base.edges, ...chain] }
    expect(g.nodes).toHaveLength(1000)
    expect(g.edges.length).toBeGreaterThan(1450)
    const t = performance.now()
    fitViewport(mergePositions(g, {}), { width: 1440, height: 900 })
    const layoutMs = performance.now() - t
    expect(layoutMs).toBeLessThan(LAYOUT_BUDGET_MS)

    // jsdom has no layout, so give the canvas a laptop viewport to cull against.
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1440)
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(900)
    const r0 = performance.now()
    const { container } = renderWithQueryI18n(
      <InfraCanvas projectId="p1" graph={g} mapMode="locked" />,
    )
    await settle()
    const renderMs = performance.now() - r0
    const mounted = container.querySelectorAll('[data-node-id]').length
    expect(renderMs).toBeLessThan(RENDER_BUDGET_MS)
    expect(mounted).toBeLessThan(MOUNTED_CARD_CAP)
  })

  it('releases listeners and intervals across mount cycles', async () => {
    const g = makeTopology(50)
    const track = (target: EventTarget) => {
      const live = new Map<string, number>()
      const add = vi.spyOn(target, 'addEventListener')
      const rem = vi.spyOn(target, 'removeEventListener')
      return () => {
        live.clear()
        for (const c of add.mock.calls) {
          if (c[2] && typeof c[2] === 'object' && c[2].once) continue
          live.set(String(c[0]), (live.get(String(c[0])) ?? 0) + 1)
        }
        for (const c of rem.mock.calls)
          live.set(String(c[0]), (live.get(String(c[0])) ?? 0) - 1)
        return [...live.entries()].filter(([, n]) => n > 0)
      }
    }
    const winLeft = track(window)
    const docLeft = track(document)
    const setI = vi.spyOn(globalThis, 'setInterval')
    const clearI = vi.spyOn(globalThis, 'clearInterval')
    const cycle = async () => {
      const { unmount } = renderWithQueryI18n(
        <InfraCanvas projectId="p1" graph={g} mapMode="locked" />,
      )
      await settle()
      unmount()
    }
    // The first cycle may register one-time framework listeners (React root events).
    await cycle()
    const winBase = winLeft()
    const docBase = docLeft()
    for (let i = 1; i < MOUNT_CYCLES; i++) await cycle()
    expect(winLeft()).toEqual(winBase)
    expect(docLeft()).toEqual(docBase)
    expect(setI.mock.calls.length).toBeLessThanOrEqual(clearI.mock.calls.length)
  })
})
