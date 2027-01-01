import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import i18n from '../../../i18n'
import type { MapTarget } from '../proxyModel'
import type { SceneState } from './flow'
import { buildLayout } from './layout'
import { ProxyScene } from './ProxyScene'

const gpu = vi.hoisted(() => ({ broken: false, states: [] as unknown[] }))

vi.mock('./engine', () => ({
  createEngine: () => {
    if (gpu.broken) throw new Error('no context')
    return {
      setLayout: vi.fn(),
      setState: (s: unknown) => gpu.states.push(s),
      setDark: vi.fn(),
      setBadge: vi.fn(),
      lookAt: vi.fn(),
      resize: vi.fn(),
      run: vi.fn(),
      dispose: vi.fn(),
    }
  },
}))

const target = (id: string, over: Partial<MapTarget> = {}): MapTarget => ({
  id,
  label: id,
  external: false,
  health: 'ok',
  domains: 1,
  ...over,
})

const show = (targets: MapTarget[]) =>
  render(
    <ProxyScene
      targets={targets}
      proxy={null}
      proxyName="HAProxy"
      activeId=""
      tracing={false}
    />,
  )

const lastState = () => gpu.states.at(-1) as SceneState

vi.mock('../ProxyActionDialogs', () => ({
  default: ({ dialog }: { dialog: string }) => <p>dialog: {dialog}</p>,
}))

// jsdom has neither observer, and without them the scene falls back.
class Observer {
  observe() {}
  disconnect() {}
}

describe('ProxyScene', () => {
  beforeAll(async () => {
    await i18n.loadNamespaces(['proxyPage', 'statePlaceholders'])
  })
  beforeEach(() => {
    vi.stubGlobal('ResizeObserver', Observer)
    vi.stubGlobal('IntersectionObserver', Observer)
    gpu.broken = false
    gpu.states = []
    vi.stubGlobal('WebGL2RenderingContext', class {})
  })
  afterEach(() => vi.unstubAllGlobals())

  it('names each destination and lets one be singled out', async () => {
    const { container } = show([
      target('app:shop'),
      target('url:api', { external: true, health: 'problem' }),
    ])
    const api = await screen.findByRole('button', { name: /url:api/ })
    expect(api).toHaveTextContent('Problem')
    expect(container.querySelector('canvas')).toHaveAttribute('aria-hidden')
    await waitFor(() =>
      expect(lastState()).toMatchObject({
        health: ['ok', 'problem'],
        waiting: false,
        hover: -1,
      }),
    )
    fireEvent.click(api)
    await waitFor(() => expect(lastState().hover).toBe(1))
  })

  it('turns each stand-in into a way to add a route', async () => {
    show([])
    const slot = await screen.findByRole('button', { name: /^Outside site/ })
    expect(screen.getByRole('button', { name: /^App/ })).toBeInTheDocument()
    await waitFor(() => expect(lastState().waiting).toBe(true))
    fireEvent.click(slot)
    expect(await screen.findByText('dialog: route')).toBeInTheDocument()
  })

  it.each(['no WebGL2', 'a failed context'])(
    'falls back to the flat map with %s',
    async (why) => {
      if (why === 'no WebGL2') {
        vi.stubGlobal('WebGL2RenderingContext', undefined)
      } else gpu.broken = true
      const { container } = show([target('app:shop')])
      await waitFor(() =>
        expect(container.querySelector('figure svg')).not.toBeNull(),
      )
      expect(container.querySelector('canvas')).toBeNull()
      expect(screen.getByText('app:shop')).toBeInTheDocument()
    },
  )
})

describe('buildLayout', () => {
  const many = ['app:a', 'app:b', 'app:c', 'app:d', 'app:e', 'app:f']

  it('keeps the traced destination when some do not fit', () => {
    const made = buildLayout(
      many.map((id) => target(id)),
      'app:f',
    )
    expect(made.nodes.map((n) => n.target?.id)).toContain('app:f')
    expect(made.nodes).toHaveLength(4)
    expect(made.hidden).toBe(2)
  })

  it.each([true, false])('keeps destinations apart (narrow: %s)', (narrow) => {
    const { nodes } = buildLayout(
      many.map((id) => target(id)),
      '',
      narrow,
    )
    nodes.forEach((a, i) =>
      nodes.slice(i + 1).forEach((b) => {
        const gap = Math.hypot(a.at[0] - b.at[0], a.at[2] - b.at[2])
        expect(gap).toBeGreaterThan(2)
      }),
    )
  })

  it('models each destination by what it is', () => {
    const kinds = buildLayout(
      [
        target('app:a'),
        target('url:b', { external: true }),
        target('dashboard'),
        target('to:10.0.0.5'),
      ],
      '',
    ).nodes.map((n) => n.kind)
    expect(new Set(kinds).size).toBe(4)
  })
})
