import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import palette from '../locales/en/palette.json'
import common from '../locales/en/common.json'
import settings from '../locales/en/settings.json'
import paletteSettings from '../locales/en/paletteSettings.json'
import type { SearchHit, SearchInterpretation } from '../queries/search'
import { appListQueryOptions } from '../queries/apps'
import type { AttentionItem } from '../lib/attention'
import { CommandPalette } from './CommandPalette'
import { usePaletteBaseItems } from '../hooks/usePaletteBaseItems'
import { createTestQueryClient } from '@/test/testQueryClient'

let experimentalOn: string[] = ['ai-chat']
const navigate = vi.fn()
const setTheme = vi.fn()
const restartApp = vi.fn()
const onOpenChange = vi.fn()
const router = { routesByPath: {} }
let problems: AttentionItem[] = []
let routeSearch: Record<string, unknown> = {}
let pathname = '/'
let canDeploy = true
let canvasShell = false

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => navigate,
  useRouter: () => router,
  useRouterState: ({
    select,
  }: {
    select: (s: {
      location: { pathname: string; search: Record<string, unknown> }
    }) => unknown
  }) => select({ location: { pathname, search: routeSearch } }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: (ns?: string) => ({
    t: (key: string, opts?: Record<string, unknown>) => {
      const tables: Record<string, unknown> = {
        palette,
        settings,
        paletteSettings,
      }
      const table: unknown = tables[ns ?? ''] ?? common
      let cur: unknown = table
      for (const part of key.split('.')) {
        cur =
          cur && typeof cur === 'object'
            ? (cur as Record<string, unknown>)[part]
            : undefined
      }
      if (typeof cur !== 'string') {
        return typeof opts?.defaultValue === 'string' ? opts.defaultValue : key
      }
      return cur.replace(/\{\{(\w+)\}\}/g, (_, k: string) =>
        String((opts?.[k] as string | number | undefined) ?? ''),
      )
    },
  }),
}))
// jsdom has no layout, so the real virtualizer would window the list down to nothing.
vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 32,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, i) => ({ index: i, start: i * 32 })),
    scrollToIndex: () => {},
  }),
}))
vi.mock('../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => experimentalOn,
}))
vi.mock('../hooks/useViewMode', () => ({
  useShellMode: () => ({
    mode: canvasShell ? 'canvas' : 'classic',
    available: canvasShell,
    setMode: vi.fn(),
  }),
}))
vi.mock('./ThemeProvider', () => ({
  useTheme: () => ({ theme: 'light', setTheme }),
}))
// The shell header chip owns these queries, so the palette only reads them.
vi.mock('./shell/useAttentionSummary', () => ({
  useAttentionSummary: () => ({ visible: problems }),
}))
vi.mock('../hooks/useCanDeploy', () => ({ useCanDeploy: () => canDeploy }))
vi.mock('../hooks/usePaletteAppActions', () => ({
  usePaletteAppActions: () => ({ restartApp, redeployApp: vi.fn() }),
}))

const hit = (over: Partial<SearchHit> & Pick<SearchHit, 'kind' | 'title'>) => ({
  ref: `${over.kind}:${over.title}`,
  score: 1,
  ...over,
})

let searchHits: SearchHit[] = []
let interpretation: SearchInterpretation | undefined
let templateRows: unknown[] = []
let alternatives: { type: string; query: string }[] = []
let searchStatus = 200
const fetchMock = vi.fn((url: string, init?: RequestInit) => {
  const json = (body: unknown, status = 200) =>
    Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  if (url.startsWith('/api/v1/search/saved')) {
    if (init?.method === 'POST') {
      return json({ id: 's1', name: 'x', query: 'y', created_at: '' })
    }
    return json({ saved: [{ id: 's9', name: 'prod apis', query: 'env:prod' }] })
  }
  if (url === '/api/v1/service-templates') return json(templateRows)
  if (url.startsWith('/api/v1/search/suggest')) return json({ suggestions: [] })
  if (url.startsWith('/api/v1/search/usage')) return json({}, 204)
  if (url.startsWith('/api/v1/search?')) {
    if (searchStatus !== 200) return json({ error: 'boom' }, searchStatus)
    return json({
      hits: searchHits,
      total: searchHits.length,
      interpretation,
      alternatives,
    })
  }
  return json({}, 404)
})

function renderPalette() {
  const client = createTestQueryClient()
  return render(
    <QueryClientProvider client={client}>
      <CommandPalette open onOpenChange={onOpenChange} />
    </QueryClientProvider>,
  )
}

// The results stay folded until Down is pressed, like Spotlight.
async function openResults(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('combobox'))
  await user.keyboard('{ArrowDown}')
}

function searchCalls(): string[] {
  return fetchMock.mock.calls
    .map((c) => c[0])
    .filter((u) => u.startsWith('/api/v1/search?'))
}

beforeEach(() => {
  canvasShell = false
  problems = []
  routeSearch = {}
  pathname = '/'
  canDeploy = true
  experimentalOn = ['ai-chat']
  searchHits = []
  templateRows = []
  alternatives = []
  searchStatus = 200
  window.localStorage.clear()
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

describe('CommandPalette', () => {
  it('allows Escape to dismiss the idle Canvas palette', () => {
    canvasShell = true
    renderPalette()
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Escape' })
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it('does not toggle the palette repeatedly when holding Ctrl+K', () => {
    renderPalette()
    fireEvent.keyDown(window, { key: 'k', ctrlKey: true, repeat: true })
    expect(onOpenChange).not.toHaveBeenCalled()
  })

  it('does not confirm a restart with a held or modified Enter', async () => {
    searchHits = [
      hit({
        kind: 'action',
        title: 'Restart api',
        ref: 'action:app.restart:api',
        app_name: 'api',
        href: '/apps/api?action=restart',
        action: { id: 'app.restart', ability: 'deploy', confirm: true },
      }),
    ]
    const user = userEvent.setup()
    renderPalette()
    const field = screen.getByRole('combobox')
    await user.type(field, 'restart api')
    await screen.findByRole('option', { name: /Restart api/ })
    await user.keyboard('{Enter}')
    fireEvent.keyDown(field, { key: 'Enter', repeat: true })
    fireEvent.keyDown(field, { key: 'Enter', ctrlKey: true })
    expect(restartApp).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('Restart api?')
    fireEvent.keyDown(field, { key: 'ArrowDown' })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('leaves Shift+Tab available for reverse keyboard navigation', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    searchHits = [
      hit({ kind: 'database', title: 'main-db', href: '/databases/main-db' }),
    ]
    const user = userEvent.setup()
    renderPalette()
    const field = screen.getByRole('combobox')
    await user.type(field, 'main')
    await screen.findByRole('option', { name: /main-db/ })
    fireEvent.keyDown(field, { key: 'Tab', shiftKey: true })
    expect(open).not.toHaveBeenCalled()
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  it('sends the current page as context and drops it from its chip', async () => {
    const user = userEvent.setup()
    pathname = '/apps/blog/logs'
    interpretation = { verb: 'restart', context: 'app:blog', parts: [] }
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'restart')
    const chip = await screen.findByRole('button', {
      name: 'Stop using blog from this page',
    })
    expect(searchCalls().at(-1)).toContain('context=app%3Ablog')
    interpretation = undefined
    await user.click(chip)
    await waitFor(() => expect(searchCalls().at(-1)).not.toContain('context='))
  })

  it('shows only the pill until the user types or presses Down', async () => {
    const user = userEvent.setup()
    renderPalette()
    expect(screen.getByRole('combobox')).toHaveAttribute(
      'aria-expanded',
      'false',
    )
    expect(screen.queryByRole('listbox')).toBeNull()
    await user.click(screen.getByRole('combobox'))
    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull())
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  it('jumps to a quick link with Alt+digit by key code, whatever character it types', () => {
    window.localStorage.setItem(
      'palette.history',
      JSON.stringify({
        items: { 'nav-dashboard': { n: 4, t: Date.now() } },
        next: {},
      }),
    )
    renderPalette()
    // Option+1 on a Mac types an inverted exclamation mark, so the code is what counts.
    const ev = fireEvent.keyDown(screen.getByRole('combobox'), {
      code: 'Digit1',
      key: '¡',
      altKey: true,
    })
    expect(ev).toBe(false)
    expect(navigate).toHaveBeenCalledWith({ to: '/', params: undefined })
  })

  describe('pinned quick links', () => {
    const pins = (list: Array<{ path: string; title: string }>) =>
      window.localStorage.setItem(
        'levelrail:pinned-pages',
        JSON.stringify(list),
      )
    const stored = () =>
      (
        JSON.parse(
          window.localStorage.getItem('levelrail:palette-bubbles') ?? '[]',
        ) as Array<{ id: string }>
      ).map((p) => p.id)

    it('shows legacy pins as bubbles and Alt+digit follows the displayed order', () => {
      pins([
        { path: '/one', title: 'One' },
        { path: '/two', title: 'Two' },
      ])
      renderPalette()
      const labels = screen
        .getAllByRole('button', { name: /^(One|Two)$/ })
        .map((b) => b.getAttribute('aria-label'))
      expect(labels).toEqual(['One', 'Two'])
      fireEvent.keyDown(screen.getByRole('combobox'), {
        code: 'Digit2',
        key: '2',
        altKey: true,
      })
      expect(navigate).toHaveBeenCalledWith({ to: '/two' })
    })

    it('pins and unpins the highlighted page with Alt+P and announces it', async () => {
      const user = userEvent.setup()
      renderPalette()
      await user.type(screen.getByRole('combobox'), 'Go to Status')
      const combo = screen.getByRole('combobox')
      fireEvent.keyDown(combo, { code: 'KeyP', key: 'π', altKey: true })
      await waitFor(() => expect(stored()).toHaveLength(1))
      expect(await screen.findByText(/^Pinned /)).toBeInTheDocument()
      expect(screen.getAllByTestId('bubble-pin-mark')).toHaveLength(1)
      fireEvent.keyDown(combo, { code: 'KeyP', key: 'π', altKey: true })
      await waitFor(() => expect(stored()).toHaveLength(0))
      expect(await screen.findByText(/^Unpinned /)).toBeInTheDocument()
    })

    it('pins a result dropped on the bubble row at the drop position', async () => {
      pins([{ path: '/one', title: 'One' }])
      const user = userEvent.setup()
      const rect = vi
        .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
        .mockReturnValue({
          left: 0,
          right: 500,
          top: 0,
          bottom: 500,
          width: 44,
          height: 44,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        })
      renderPalette()
      await user.type(screen.getByRole('combobox'), 'Go to Status')
      const row = await screen.findByRole('option', { name: /Go to Status/ })
      fireEvent.pointerDown(row, {
        button: 0,
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 300,
        clientY: 100,
      })
      fireEvent.pointerMove(row, {
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 10,
        clientY: 10,
      })
      expect(
        screen.getByRole('group', { name: 'Quick links' }),
      ).toHaveAttribute('data-drop', 'true')
      fireEvent.pointerUp(row, {
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 10,
        clientY: 10,
      })
      rect.mockRestore()
      fireEvent.click(row)
      expect(navigate).not.toHaveBeenCalled()
      await waitFor(() =>
        expect(stored()).toEqual([
          expect.stringMatching(/^item:/),
          'path:/one',
        ]),
      )
      expect(
        screen.getByRole('group', { name: 'Quick links' }),
      ).not.toHaveAttribute('data-drop')
    })

    it('does not start a drag below the threshold, so a click still opens the row', async () => {
      const user = userEvent.setup()
      renderPalette()
      await user.type(screen.getByRole('combobox'), 'Go to Status')
      const row = await screen.findByRole('option', { name: /Go to Status/ })
      fireEvent.pointerDown(row, {
        button: 0,
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 300,
        clientY: 100,
      })
      fireEvent.pointerMove(row, {
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 301,
        clientY: 100,
      })
      fireEvent.pointerUp(row, {
        pointerId: 1,
        pointerType: 'mouse',
        clientX: 301,
        clientY: 100,
      })
      fireEvent.click(row)
      expect(navigate).toHaveBeenCalled()
      expect(stored()).toHaveLength(0)
    })
  })

  it('keeps the footer outside the scrolling list so rows never sit under it', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    const list = screen.getByRole('listbox')
    expect(list).toHaveClass('min-h-0', 'flex-1', 'overflow-y-auto')
    const panel = document.querySelector('[data-slot="command-palette-panel"]')
    expect(panel).toHaveClass('flex', 'flex-col', 'min-h-0')
    const footer = document.querySelector(
      '[data-slot="command-palette-footer"]',
    )
    expect(footer).toHaveClass('shrink-0')
    expect(list.contains(footer)).toBe(false)
  })
  it('exposes combobox, listbox and option roles with hint chips', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    expect(screen.getByRole('combobox')).toBeInTheDocument()
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    expect(
      screen.getByRole('option', { name: /Go to Status/ }),
    ).toBeInTheDocument()
    expect(screen.getByText('Esc')).toBeInTheDocument()
  })

  it('fires no list-all or search requests just by opening', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await screen.findByRole('option', { name: /prod apis/ })
    const urls = fetchMock.mock.calls.map((c) => c[0])
    // Mail actions need the mail status and the caller's abilities, and the org switcher entry the org list, all cheap reads.
    // The starter actions read the app list once the palette is open (never a search or any other list).
    expect(
      urls.every(
        (u) =>
          u.startsWith('/api/v1/search') ||
          u.startsWith('/api/v1/mail/status') ||
          u.startsWith('/api/v1/teams') ||
          u.startsWith('/api/v1/users') ||
          u === '/api/v1/apps',
      ),
    ).toBe(true)
    expect(searchCalls()).toHaveLength(0)
  })

  it('lists a current problem and opens its fix', async () => {
    problems = [
      {
        id: 'p1',
        severity: 'critical',
        title: 'web is crash looping',
        detail: 'Restarted 5 times',
        target: { kind: 'app', name: 'web' },
        fix: { label: 'Open logs', to: '/apps/web/logs' },
      },
    ]
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await user.click(screen.getByRole('option', { name: /crash looping/ }))
    expect(navigate).toHaveBeenCalledWith({ to: '/apps/web/logs' })
  })

  it('navigates from a static action by clicking', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await user.click(screen.getByRole('option', { name: /Go to Status/ }))
    expect(navigate).toHaveBeenCalledWith({ to: '/status', params: undefined })
  })

  it('opens the assistant from the first suggestion with Enter', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await user.keyboard('{Enter}')
    expect(navigate).toHaveBeenCalledWith({ to: '/ai-assistant' })
  })

  it('lists locked destinations while a beta feature is off', async () => {
    experimentalOn = []
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    expect(
      screen.getByRole('option', { name: /Load balancers/ }),
    ).toHaveTextContent(/Locked beta feature/)
  })

  it.each([
    ['releases', 'Releases'],
    ['calendar', 'Deploy calendar'],
    ['open ports', 'Open ports'],
    ['firewall rules', 'Firewall rules'],
    ['firewall traffic', 'Firewall traffic'],
    ['firewall audit', 'Firewall audit'],
    ['redirects', 'CDN redirects'],
    ['cache', 'CDN caches'],
    ['cdn routing', 'CDN routing'],
  ])('offers a page for %s', async (query, label) => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), query)
    expect(
      await screen.findByRole('option', { name: new RegExp(label) }),
    ).toBeInTheDocument()
  })

  it('searches the server once, debounced, and shows grouped hits', async () => {
    searchHits = [
      hit({ kind: 'app', title: 'api', ref: 'app:api' }),
      hit({
        kind: 'node',
        title: 'fsn1-a',
        ref: 'node:fsn1-a',
        href: '/nodes/1',
      }),
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'api')
    expect(
      await screen.findByRole('option', { name: /fsn1-a/ }),
    ).toBeInTheDocument()
    expect(searchCalls()).toHaveLength(1)
    expect(searchCalls()[0]).toContain('q=api')
    expect(screen.getByRole('option', { name: /^api/ })).toBeInTheDocument()
  })

  it('offers node actions for the focused Canvas database node', async () => {
    routeSearch = { node: 'database:pg' }
    const user = userEvent.setup()
    renderPalette()
    await user.click(screen.getByRole('combobox'))
    await user.keyboard('{ArrowDown}')
    expect(
      await screen.findByRole('option', { name: /Open logs of pg/ }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('option', { name: /Open pg in Classic/ }),
    ).toBeTruthy()
    expect(screen.queryByRole('option', { name: /Restart pg/ })).toBeNull()
  })

  it('offers actions for the focused map card when no node param is set', async () => {
    const card = document.createElement('div')
    card.setAttribute('data-node-id', 'database:pg')
    card.tabIndex = 0
    document.body.appendChild(card)
    const user = userEvent.setup()
    renderPalette()
    act(() => card.focus())
    await user.click(screen.getByRole('combobox'))
    await user.keyboard('{ArrowDown}')
    expect(
      await screen.findByRole('option', { name: /Open logs of pg/ }),
    ).toBeInTheDocument()
    card.remove()
    // The tracker is module level, so reset it for the next test.
    act(() => {
      document.body.dispatchEvent(new FocusEvent('focusin', { bubbles: true }))
    })
  })

  it('shows the idle list at once on the Canvas shell', () => {
    canvasShell = true
    renderPalette()
    expect(screen.getAllByRole('option').length).toBeGreaterThan(0)
  })

  it('lists node actions in the idle palette and drops restart duplicates', async () => {
    routeSearch = { node: 'app:api' }
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    expect(
      await screen.findByRole('option', { name: /Open logs of api/ }),
    ).toBeInTheDocument()
    await user.clear(screen.getByRole('combobox'))
    searchHits = [
      hit({
        kind: 'action',
        title: 'Restart api',
        ref: 'action:app.restart:api',
        app_name: 'api',
        href: '/apps/api?action=restart',
        action: { id: 'app.restart', ability: 'deploy', confirm: true },
      }),
    ]
    await user.type(screen.getByRole('combobox'), 'restart api')
    await screen.findByRole('option', { name: /Restart api/ })
    expect(screen.getAllByRole('option', { name: /Restart api/ })).toHaveLength(
      1,
    )
  })

  it('shows read only node actions at once and hides restart without deploy rights', () => {
    canDeploy = false
    routeSearch = { node: 'app:api' }
    renderPalette()
    const options = screen.getAllByRole('option')
    expect(options[0]).toHaveAccessibleName(/Open logs of api/)
    expect(screen.queryByRole('option', { name: /Restart api/ })).toBeNull()
  })

  it('ranks the node restart above generic rows when searching', async () => {
    routeSearch = { node: 'app:api' }
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'restart')
    await screen.findByRole('option', { name: /Restart api/ })
    expect(screen.getAllByRole('option')[0]).toHaveAccessibleName(/Restart api/)
  })

  it('runs a confirm-gated action only after confirming', async () => {
    searchHits = [
      hit({
        kind: 'action',
        title: 'Restart api',
        ref: 'action:app.restart:api',
        app_name: 'api',
        href: '/apps/api?action=restart',
        action: { id: 'app.restart', ability: 'deploy', confirm: true },
      }),
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'restart api')
    await screen.findByRole('option', { name: /Restart api/ })
    await user.keyboard('{Enter}')
    expect(restartApp).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('Restart api?')
    await user.keyboard('{Enter}')
    expect(restartApp).toHaveBeenCalledWith('api')
    expect(
      fetchMock.mock.calls.some((c) => c[0] === '/api/v1/search/usage'),
    ).toBe(true)
  })

  it('cancels a pending confirm with Escape without closing', async () => {
    searchHits = [
      hit({
        kind: 'action',
        title: 'Stop api',
        ref: 'action:app.stop:api',
        href: '/apps/api?action=stop',
        action: { id: 'app.stop', ability: 'deploy', confirm: true },
      }),
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'stop')
    await screen.findByRole('option', { name: /Stop api/ })
    await user.keyboard('{Enter}')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  it('turns a typed scope into a removable chip and sends it', async () => {
    const user = userEvent.setup()
    renderPalette()
    const input = screen.getByRole('combobox')
    await user.type(input, 'app:web restart')
    const chip = screen.getByRole('button', { name: 'Remove filter app:web' })
    await waitFor(() =>
      expect(searchCalls().some((u) => u.includes('q=app%3Aweb+restart'))).toBe(
        true,
      ),
    )
    await user.click(chip)
    expect(
      screen.queryByRole('button', { name: 'Remove filter app:web' }),
    ).toBeNull()
  })

  it('removes the last chip with Backspace on empty text', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'env:prod ')
    expect(
      screen.getByRole('button', { name: 'Remove filter env:prod' }),
    ).toBeInTheDocument()
    await user.keyboard('{Backspace}')
    expect(
      screen.queryByRole('button', { name: 'Remove filter env:prod' }),
    ).toBeNull()
  })

  it('suggests scope keys and kind values', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'ki')
    await user.click(await screen.findByRole('option', { name: 'kind:' }))
    await user.type(screen.getByRole('combobox'), 'act')
    await user.click(await screen.findByRole('option', { name: 'kind:action' }))
    expect(
      screen.getByRole('button', { name: 'Remove filter kind:action' }),
    ).toBeInTheDocument()
  })

  it('caps a group and expands it with Show all', async () => {
    searchHits = Array.from({ length: 7 }, (_, i) =>
      hit({ kind: 'domain', title: `site${i}.example.com`, href: '/d' }),
    )
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'site')
    await screen.findByRole('option', { name: /site0/ })
    expect(screen.queryByRole('option', { name: /site6/ })).toBeNull()
    await user.click(screen.getByRole('option', { name: 'Show all 7' }))
    expect(
      await screen.findByRole('option', { name: /site6/ }),
    ).toBeInTheDocument()
  })

  it('opens the hit in a new tab with Tab', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    searchHits = [
      hit({ kind: 'database', title: 'main-db', href: '/databases/main-db' }),
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'main')
    await screen.findByRole('option', { name: /main-db/ })
    await user.keyboard('{Tab}')
    expect(open).toHaveBeenCalledWith(
      '/databases/main-db',
      '_blank',
      'noopener,noreferrer',
    )
  })

  it('navigates to a hit href with its query string split out', async () => {
    searchHits = [
      hit({
        kind: 'action',
        title: 'Deploy api',
        ref: 'action:app.deploy:api',
        href: '/apps/api?action=deploy',
        action: { id: 'app.deploy', ability: 'deploy', confirm: false },
      }),
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'deploy')
    await user.click(await screen.findByRole('option', { name: /Deploy api/ }))
    expect(navigate).toHaveBeenCalledWith({
      to: '/apps/api',
      search: { action: 'deploy' },
    })
  })

  it('clears the input on the first Escape and closes on the second', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'abc')
    await user.keyboard('{Escape}')
    expect(screen.getByRole('combobox')).toHaveValue('')
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
    await user.keyboard('{Escape}')
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it('shows an error with Retry and the built-in commands as fallback', async () => {
    searchStatus = 500
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'status')
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeVisible()
    expect(screen.queryByText(/No results/)).toBeNull()
    expect(
      screen.getByRole('option', { name: /Go to Status/ }),
    ).toBeInTheDocument()
    searchStatus = 200
    searchHits = [hit({ kind: 'app', title: 'status-page', ref: 'app:s' })]
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(
      await screen.findByRole('option', { name: /status-page/ }),
    ).toBeInTheDocument()
  })

  it('shows searching, not no results, while the input is debouncing', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'zzzzqq')
    expect(screen.getByText('Searching...')).toBeInTheDocument()
    expect(screen.queryByText(/No results/)).toBeNull()
  })

  it('offers to ask the assistant when nothing matches', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'zzzzqq')
    await user.click(
      await screen.findByRole('option', { name: /Ask the assistant/ }),
    )
    expect(navigate).toHaveBeenCalledWith({ to: '/ai-assistant' })
  })

  it('offers the closest name and log search, with the assistant last', async () => {
    alternatives = [
      { type: 'closest', query: 'zzzzqa' },
      { type: 'logs', query: 'zzzzqq' },
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'zzzzqq')
    await screen.findByRole('option', { name: /Did you mean "zzzzqa"/ })
    const rows = screen.getAllByRole('option').map((o) => o.textContent)
    expect(rows[rows.length - 1]).toMatch(/Ask the assistant/)
    await user.click(screen.getByRole('option', { name: /Search logs for/ }))
    expect(navigate).toHaveBeenCalledWith({
      to: '/log-search',
      search: { q: 'zzzzqq' },
    })
  })

  it('selects the intent hit and reruns without a removed part', async () => {
    searchHits = [
      hit({ kind: 'app', title: 'web' }),
      hit({ kind: 'deployment', title: 'Failed deployments', ref: 'page:x' }),
    ]
    interpretation = {
      intent_ref: 'page:x',
      parts: [{ type: 'state', value: 'failed', without: 'deploys' }],
    }
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'failed deploys')
    const first = await screen.findByRole('option', {
      name: /Failed deployments/,
    })
    expect(first).toHaveAttribute('aria-selected', 'true')
    await user.click(
      screen.getByRole('button', { name: 'Remove state failed' }),
    )
    expect(screen.getByRole('combobox')).toHaveValue('deploys ')
    interpretation = undefined
  })

  it('gives every base item a unique key', () => {
    router.routesByPath = { '/dns': {} }
    const client = createTestQueryClient()
    const { result } = renderHook(() => usePaletteBaseItems(vi.fn()), {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })
    const keys = result.current.map((i) => i.key)
    expect(keys).toContain('nav-dns')
    expect(keys.filter((k, i) => keys.indexOf(k) !== i)).toEqual([])
    router.routesByPath = {}
  })

  it('answers "why is my site down" with the failing apps only', async () => {
    problems = [
      {
        id: 'p1',
        severity: 'critical',
        title: 'blog is down',
        detail: '',
        target: { kind: 'app', name: 'blog' },
      },
    ]
    templateRows = [
      {
        id: 'kuma',
        name: 'Site monitor',
        category: 'x',
        slogan: 'why is my site down',
      },
    ]
    interpretation = { verb: 'diagnose', state: 'failing', parts: [] }
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'why is my site down')
    const first = await screen.findByRole('option', { name: /Diagnose blog/ })
    expect(first).toHaveAttribute('aria-selected', 'true')
    expect(screen.queryByRole('option', { name: /Site monitor/ })).toBeNull()
    interpretation = undefined
  })

  it('lists a typo hit for a safe verb above pages', async () => {
    searchHits = [
      hit({
        kind: 'action',
        title: 'Deploy blog',
        ref: 'action:app.deploy:blog',
        action: { id: 'app.deploy', ability: 'deploy', confirm: true },
      }),
    ]
    interpretation = { verb: 'deploy', parts: [] }
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'deploy blgo')
    await screen.findByRole('option', { name: /Deploy blog/ })
    expect(screen.getAllByRole('option')[0]).toHaveTextContent('Deploy blog')
    interpretation = undefined
  })

  it('lists the create group when typing new', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'new')
    expect(
      await screen.findByRole('option', { name: /Create database/ }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('option', { name: /Add domain/ }),
    ).toBeInTheDocument()
  })

  it('applies a saved search from the idle list and saves the current one', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await user.click(await screen.findByRole('option', { name: /prod apis/ }))
    expect(
      screen.getByRole('button', { name: 'Remove filter env:prod' }),
    ).toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: 'Save search' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          (c) => c[0] === '/api/v1/search/saved' && c[1]?.method === 'POST',
        ),
      ).toBe(true),
    )
  })

  it('records a selection as a recent destination', async () => {
    const user = userEvent.setup()
    renderPalette()
    await openResults(user)
    await user.click(screen.getByRole('option', { name: /Go to Nodes/ }))
    expect(window.localStorage.getItem('palette.recent')).toBe(
      JSON.stringify(['action-nodes']),
    )
  })

  it('ranks related pages for container and suggests a Portainer template', async () => {
    templateRows = [
      {
        id: 'portainer',
        name: 'Portainer',
        slogan: 'Manage Docker containers',
        category: 'tools',
        documentation_url: '',
        requires_configuration: false,
      },
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'container')
    await screen.findByRole('option', { name: /Portainer/ })
    const names = screen.getAllByRole('option').map((o) => o.textContent ?? '')
    const registry = names.findIndex((n) => /Registry credentials/.test(n))
    expect(registry).toBe(0)
    expect(names.findIndex((n) => /Portainer/.test(n))).toBeGreaterThan(
      registry,
    )
    expect(names.some((n) => /Go to Status/.test(n))).toBe(false)
  })

  it('puts Databases and Backups first when typing db', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'db')
    const names = (await screen.findAllByRole('option')).map(
      (o) => o.textContent ?? '',
    )
    expect(names[0]).toMatch(/Databases/)
    expect(names.slice(0, 3).join('|')).toMatch(/Backups/)
    expect(names.join('|')).toMatch(/Create database/)
  })

  it('shows a preview card for the highlighted item and follows ArrowDown', async () => {
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'db')
    const preview = await screen.findByRole('complementary', {
      name: 'Preview',
    })
    expect(preview).toHaveTextContent('Managed databases')
    expect(preview).toHaveTextContent('/databases')
    await user.keyboard('{ArrowDown}')
    expect(preview).not.toHaveTextContent('Managed databases')
  })

  it('shows a Deploy action for a template preview', async () => {
    templateRows = [
      {
        id: 'portainer',
        name: 'Portainer',
        slogan: 'Manage Docker containers',
        category: 'tools',
        documentation_url: '',
        requires_configuration: false,
      },
    ]
    const user = userEvent.setup()
    renderPalette()
    await user.type(screen.getByRole('combobox'), 'portainer')
    await screen.findByRole('option', { name: /Portainer/ })
    const preview = screen.getByRole('complementary', { name: 'Preview' })
    expect(preview).toHaveTextContent('Template')
    await user.click(screen.getByRole('button', { name: /Deploy/ }))
    expect(navigate).toHaveBeenCalledWith({
      to: '/deploy',
      search: { template: 'portainer' },
    })
  })

  it('recommends create and import when there are no apps yet', async () => {
    const client = createTestQueryClient()
    client.setQueryData(appListQueryOptions().queryKey, [])
    render(
      <QueryClientProvider client={client}>
        <CommandPalette open onOpenChange={onOpenChange} />
      </QueryClientProvider>,
    )
    await openResults(userEvent.setup())
    expect(
      screen.getByRole('option', { name: /Bring existing apps/ }),
    ).toHaveTextContent(/Bring existing apps/)
  })

  it('drops the preview pane on narrow screens', () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
    }))
    renderPalette()
    expect(screen.queryByRole('complementary')).toBeNull()
  })
})
