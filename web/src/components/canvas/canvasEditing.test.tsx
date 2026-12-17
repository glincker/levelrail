import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import infra from '../../locales/en/infraCanvas.json'
import { addServiceRef, suggestName, type DraftOp } from '../../lib/canvasDraft'
import { InfraCanvasConnectHandle } from '../topology/InfraCanvasConnectHandle'
import { PALETTE_MIME } from '../topology/InfraCanvas'
import { CanvasChangeBar } from './CanvasChangeBar'
import { ConnectForm } from './CanvasForms'
import { CanvasMobileList } from './CanvasMobileList'
import { CanvasPalette } from './CanvasPalette'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('@/queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas', 'infraCanvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en, infraCanvas: infra } },
  interpolation: { escapeValue: false },
})

const wrap = (node: React.ReactNode) => (
  <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
)

const graph = {
  nodes: [
    { id: 'app:web', kind: 'app' as const, label: 'web', draft: true },
    { id: 'database:main', kind: 'database' as const, label: 'main' },
  ],
  edges: [
    {
      from: 'app:web',
      to: 'database:main',
      kind: 'database_binding' as const,
    },
  ],
}

describe('suggestName', () => {
  it('numbers past names that are taken', () => {
    expect(suggestName('web', graph, 'app')).toBe('web-2')
    expect(suggestName('redis', graph, 'database')).toBe('redis')
  })
})

describe('CanvasPalette', () => {
  it('adds on click and carries the item when dragged', async () => {
    const onAdd = vi.fn()
    const setData = vi.fn()
    render(wrap(<CanvasPalette draggable onAdd={onAdd} />))
    const redis = screen.getByRole('button', { name: 'Add Redis database' })
    await userEvent.click(redis)
    expect(onAdd).toHaveBeenCalledWith('redis')
    fireEvent.dragStart(redis, { dataTransfer: { setData } })
    expect(setData).toHaveBeenCalledWith(PALETTE_MIME, 'redis')
  })
})

describe('CanvasChangeBar', () => {
  const ops: DraftOp[] = [
    { id: '1', type: 'connect', app: 'web', database: 'main', envVar: '' },
  ]

  it('is absent without changes, then lists, discards and reviews', async () => {
    const handlers = {
      onRemoveOp: vi.fn(),
      onDiscard: vi.fn(),
      onReview: vi.fn(),
    }
    const { rerender } = render(
      wrap(<CanvasChangeBar ops={[]} canReview {...handlers} />),
    )
    expect(screen.queryByRole('button')).toBeNull()
    rerender(wrap(<CanvasChangeBar ops={ops} canReview {...handlers} />))
    expect(screen.getByText('1 pending change')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Details' }))
    await userEvent.click(
      screen.getByRole('button', { name: /Remove from draft/ }),
    )
    expect(handlers.onRemoveOp).toHaveBeenCalledWith('1')
    await userEvent.click(
      screen.getByRole('button', { name: 'Review changes' }),
    )
    expect(handlers.onReview).toHaveBeenCalled()
  })
})

describe('InfraCanvasConnectHandle', () => {
  it('reports the box the line is dropped on', () => {
    const onDrop = vi.fn()
    const target = document.createElement('button')
    target.dataset.nodeId = 'database:main'
    document.elementFromPoint = () => target
    HTMLElement.prototype.setPointerCapture = vi.fn()
    const { container } = render(
      <InfraCanvasConnectHandle
        appId="app:web"
        position={{ x: 0, y: 0 }}
        scale={1}
        title="connect"
        onDrag={vi.fn()}
        onDrop={onDrop}
      />,
    )
    const handle = container.querySelector('[data-connect-handle]')
    if (!handle) throw new Error('no handle')
    fireEvent.pointerDown(handle, { button: 0, pointerId: 1 })
    fireEvent.pointerUp(handle, { pointerId: 1 })
    expect(onDrop).toHaveBeenCalledTimes(1)
    expect(onDrop.mock.calls[0]?.slice(0, 2)).toEqual([
      'app:web',
      'database:main',
    ])
  })
})

describe('CanvasMobileList', () => {
  it('lists boxes by kind, expands them and disconnects', async () => {
    const onDisconnect = vi.fn()
    render(wrap(<CanvasMobileList graph={graph} onDisconnect={onDisconnect} />))
    const row = screen.getByRole('button', { name: /web/ })
    expect(row.textContent).toContain('Draft, not applied yet')
    await userEvent.click(row)
    expect(screen.queryByRole('link')).toBeNull()
    await userEvent.click(
      screen.getByRole('button', {
        name: 'Remove connection from web to main',
      }),
    )
    expect(onDisconnect).toHaveBeenCalledWith('web', 'main')
  })
})

describe('ConnectForm', () => {
  const pick = async (label: string, value: string) =>
    userEvent.selectOptions(screen.getByLabelText(label), value)

  it('resets after adding', async () => {
    const onConnect = vi.fn()
    render(
      wrap(
        <ConnectForm
          apps={['web']}
          databases={['main']}
          onConnect={onConnect}
        />,
      ),
    )
    await pick('App', 'web')
    await pick('Database', 'main')
    await userEvent.click(
      screen.getByRole('button', { name: 'Add connection' }),
    )
    expect(onConnect).toHaveBeenCalledWith('web', 'main', '')
    expect(screen.getByLabelText<HTMLSelectElement>('App').value).toBe('web')
  })

  it('prefills the first app and the first unconnected database', () => {
    render(
      wrap(
        <ConnectForm
          apps={['web']}
          databases={['main', 'cache']}
          existing={['web>main']}
          onConnect={vi.fn()}
        />,
      ),
    )
    expect(screen.getByLabelText<HTMLSelectElement>('App').value).toBe('web')
    expect(screen.getByLabelText<HTMLSelectElement>('Database').value).toBe(
      'cache',
    )
    expect(
      screen
        .getByRole('button', { name: 'Add connection' })
        .hasAttribute('disabled'),
    ).toBe(false)
  })

  it('blocks a connection that already exists', async () => {
    const onConnect = vi.fn()
    render(
      wrap(
        <ConnectForm
          apps={['web']}
          databases={['main']}
          existing={['web>main']}
          onConnect={onConnect}
        />,
      ),
    )
    await pick('App', 'web')
    await pick('Database', 'main')
    expect(screen.getByText('These two are already connected.')).toBeTruthy()
    expect(
      screen
        .getByRole('button', { name: 'Add connection' })
        .hasAttribute('disabled'),
    ).toBe(true)
  })
})

describe('app to app drag', () => {
  it('queues one wire op for an app dropped on an app', () => {
    const live = {
      nodes: [
        { id: 'app:web', kind: 'app' as const, label: 'web' },
        { id: 'app:wiki-js', kind: 'app' as const, label: 'wiki-js' },
      ],
      edges: [],
    }
    const envVar = 'WIKI_JS_URL'
    const ops = addServiceRef([], live, 'web', 'wiki-js', envVar, 'op-1')
    expect(ops).toEqual([
      {
        id: 'op-1',
        type: 'add-service-ref',
        app: 'web',
        target: 'wiki-js',
        envVar,
      },
    ])
  })
})
