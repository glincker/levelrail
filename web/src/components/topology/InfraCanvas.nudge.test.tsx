import { act, fireEvent, screen } from '@testing-library/react'
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { ProjectTopologyGraph } from '../../types/projectTopology'
import { InfraCanvas } from './InfraCanvas'

const api = vi.hoisted(() => ({
  fetch: vi.fn(),
  patch: vi.fn(),
  del: vi.fn(),
}))
vi.mock('../../queries/canvasLayout', () => ({
  fetchCanvasLayout: api.fetch,
  patchCanvasLayout: api.patch,
  deleteCanvasLayout: api.del,
}))

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  useRouter: () => ({ navigate: vi.fn(), buildLocation: () => ({ href: '' }) }),
  useNavigate: () => vi.fn(),
}))

const graph: ProjectTopologyGraph = {
  nodes: [
    { id: 'app:web', kind: 'app', label: 'web' },
    { id: 'app:api', kind: 'app', label: 'api' },
  ],
  edges: [],
}

let raf: MockInstance<typeof window.requestAnimationFrame>

beforeEach(() => {
  vi.useFakeTimers()
  api.fetch.mockResolvedValue({})
  api.patch.mockResolvedValue(undefined)
  api.del.mockResolvedValue(undefined)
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
  raf = vi.spyOn(window, 'requestAnimationFrame')
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('InfraCanvas keyboard nudge', () => {
  it('stays bounded after six ArrowRight presses on a focused card', async () => {
    renderWithQueryI18n(
      <InfraCanvas projectId="p1" graph={graph} mapMode="edit" />,
    )
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100)
    })
    const card = screen.getByRole('button', { name: /web/ })
    card.focus()
    const before = raf.mock.calls.length
    for (let i = 0; i < 6; i++) fireEvent.keyDown(card, { key: 'ArrowRight' })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000)
    })
    expect(raf.mock.calls.length - before).toBeLessThan(12)
    expect(api.patch.mock.calls.length).toBeLessThanOrEqual(2)
  })
})

describe('InfraCanvas locked arrows', () => {
  it('pans the map when an arrow key bubbles from a card', async () => {
    renderWithQueryI18n(
      <InfraCanvas projectId="p1" graph={graph} mapMode="locked" />,
    )
    await act(async () => {
      await vi.advanceTimersByTimeAsync(100)
    })
    const card = screen.getByRole('button', { name: /web/ })
    const layer = card.closest('[style*="scale("]') as HTMLElement
    const before = layer.style.transform
    card.focus()
    fireEvent.keyDown(card, { key: 'ArrowRight' })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500)
    })
    expect(layer.style.transform).not.toBe(before)
  })
})

describe('InfraCanvas wall escape', () => {
  it('exits on the first Escape with focus on the body', () => {
    const onMode = vi.fn()
    renderWithQueryI18n(
      <InfraCanvas
        projectId="p1"
        graph={graph}
        mapMode="wall"
        onMapModeChange={onMode}
      />,
    )
    ;(document.activeElement as HTMLElement | null)?.blur()
    fireEvent.keyDown(document.body, { key: 'Escape' })
    expect(onMode).toHaveBeenCalledWith('locked')
  })

  it('leaves Escape to an open menu', () => {
    const onMode = vi.fn()
    renderWithQueryI18n(
      <>
        <div role="menu">
          <button type="button">item</button>
        </div>
        <InfraCanvas
          projectId="p1"
          graph={graph}
          mapMode="wall"
          onMapModeChange={onMode}
        />
      </>,
    )
    fireEvent.keyDown(screen.getByRole('button', { name: 'item' }), {
      key: 'Escape',
    })
    expect(onMode).not.toHaveBeenCalled()
  })
})
