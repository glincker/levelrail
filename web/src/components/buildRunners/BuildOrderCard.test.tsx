import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import deploysEn from '../../locales/en/deploys.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BuildOrderCard } from './BuildOrderCard'
import { moveId, payloadOrder } from '../../lib/buildPlacement'
import { RunnersPanel } from './RunnersPanel'
import type { BuildPlacement } from '../../queries/buildRunners'

const root = vi.hoisted(() => ({ value: true }))
const toastAdd = vi.hoisted(() => vi.fn())
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))
vi.mock('@/components/ui/toast', () => ({ toast: { add: toastAdd } }))
vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

function wrap(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

const base: BuildPlacement = {
  order: ['mac1', 'cloud1'],
  default_node: '',
  control_plane_policy: 'last_resort',
  nodes: [
    {
      id: 'mac1',
      name: 'studio-mac',
      kind: 'mac',
      status: 'sleeping',
      arch: 'darwin/arm64',
      slots_used: 0,
      slots_total: 2,
      position: 1,
      listed: true,
      default: false,
    },
    {
      id: 'cloud1',
      name: 'hetzner-1',
      kind: 'cloud',
      status: 'online',
      arch: 'linux/amd64',
      slots_used: 1,
      slots_total: 4,
      position: 2,
      listed: true,
      default: false,
    },
    {
      id: 'control_plane',
      name: 'This server',
      kind: 'control_plane',
      status: 'online',
      arch: 'linux/amd64',
      slots_used: 0,
      slots_total: 2,
      position: 0,
      listed: false,
      default: false,
    },
  ],
}

let view: BuildPlacement = base
let puts: unknown[] = []
let putStatus = 200
const urls: string[] = []

function mockApi() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      urls.push(url)
      if (url.includes('/builds/placement')) {
        if (init?.method === 'PUT') {
          puts.push(
            JSON.parse(typeof init.body === 'string' ? init.body : '{}'),
          )
          if (putStatus !== 200) {
            return Promise.resolve(
              new Response(
                JSON.stringify({ error: 'order: unknown node "x"' }),
                {
                  status: putStatus,
                },
              ),
            )
          }
        }
        return Promise.resolve(new Response(JSON.stringify(view)))
      }
      if (url.includes('/builds/runners')) {
        return Promise.resolve(
          new Response(JSON.stringify({ strategy: 'first', runners: [] })),
        )
      }
      return Promise.resolve(new Response('{}'))
    }),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  view = base
  puts = []
  putStatus = 200
  urls.length = 0
  root.value = true
  toastAdd.mockReset()
})

describe('BuildOrderCard', () => {
  it('renders the order with the first row preferred and a sleeping Mac', async () => {
    mockApi()
    wrap(<BuildOrderCard />)
    const rows = await screen.findAllByTestId('placement-row')
    expect(rows[0]).toHaveTextContent('studio-mac')
    expect(rows[0]).toHaveTextContent('Preferred')
    expect(rows[0]).toHaveTextContent('Mac')
    expect(rows[0]).toHaveTextContent('Sleeping')
    expect(rows[1]).toHaveTextContent('hetzner-1')
    expect(rows[2]).toHaveTextContent('Used only as a last resort')
  })

  it('reorders with the keyboard buttons and saves the new order', async () => {
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.click(screen.getByRole('button', { name: 'Move hetzner-1 up' }))
    expect(screen.getByRole('status')).toHaveTextContent(
      'hetzner-1 moved to position 1 of 2',
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      order: ['cloud1', 'mac1'],
      default_node: '',
      control_plane_policy: 'last_resort',
    })
  })

  it('saves a policy change and includes the control plane when allowed', async () => {
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.click(
      screen.getByRole('radio', { name: /Treat as a normal build node/ }),
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toEqual({
      order: ['mac1', 'cloud1', 'control_plane'],
      default_node: '',
      control_plane_policy: 'allow',
    })
  })

  it('warns on never and offers a fix when no build node is online', async () => {
    view = {
      ...base,
      nodes: (base.nodes ?? []).map((n) =>
        n.kind === 'control_plane' ? n : { ...n, status: 'offline' as const },
      ),
    }
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.click(
      screen.getByRole('radio', { name: /Never build on this server/ }),
    )
    expect(
      screen.getByText(/every build will be refused right now/),
    ).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'Switch to Last resort' }),
    )
    await waitFor(() => expect(puts).toHaveLength(1))
    expect(puts[0]).toMatchObject({ control_plane_policy: 'last_resort' })
  })

  it('shows the plain warning when a build node is online', async () => {
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.click(
      screen.getByRole('radio', { name: /Never build on this server/ }),
    )
    expect(
      screen.getByText(/Builds will fail with a clear message/),
    ).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Switch to Last resort' }),
    ).toBeNull()
  })

  it('toasts the API validation error', async () => {
    putStatus = 400
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.selectOptions(
      screen.getByLabelText('Default build node'),
      'cloud1',
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(toastAdd).toHaveBeenCalled())
    const arg = toastAdd.mock.calls[0]?.[0] as {
      type: string
      description: string
    }
    expect(arg?.type).toBe('error')
    expect(arg?.description).toContain('unknown node')
  })

  it('reset restores the saved state', async () => {
    mockApi()
    const user = userEvent.setup()
    wrap(<BuildOrderCard />)
    await screen.findAllByTestId('placement-row')
    await user.click(screen.getByRole('button', { name: 'Move hetzner-1 up' }))
    await user.click(screen.getByRole('button', { name: 'Reset' }))
    const rows = screen.getAllByTestId('placement-row')
    expect(rows[0]).toHaveTextContent('studio-mac')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  })

  it('handles null lists', async () => {
    view = { ...base, order: null, nodes: null }
    mockApi()
    wrap(<BuildOrderCard />)
    expect(await screen.findByRole('list')).toBeInTheDocument()
    expect(screen.queryAllByTestId('placement-row')).toHaveLength(0)
  })
})

describe('RunnersPanel placement gating', () => {
  const runners = {
    strategy: 'first',
    runners: [
      {
        id: 'local',
        name: 'Control plane',
        kind: 'control_plane',
        status: 'ready',
        health: 'ok',
        slots_used: 0,
        slots_total: 2,
        waiting: 0,
        load: 0,
        pressure: 'none',
        labels: null,
      },
    ],
  }
  function mockRunners() {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        urls.push(url)
        if (url.includes('/builds/runners')) {
          return Promise.resolve(new Response(JSON.stringify(runners)))
        }
        if (url.includes('/builds/placement')) {
          return Promise.resolve(new Response(JSON.stringify(base)))
        }
        return Promise.resolve(new Response('{}'))
      }),
    )
  }

  it('does not request placement for a non-root account', async () => {
    root.value = false
    mockRunners()
    wrap(<RunnersPanel />)
    await screen.findByTestId('runner-card')
    expect(urls.some((u) => u.includes('/builds/placement'))).toBe(false)
    expect(screen.queryByTestId('build-order-card')).toBeNull()
  })

  it('shows the card for root', async () => {
    mockRunners()
    wrap(<RunnersPanel />)
    expect(await screen.findByTestId('build-order-card')).toBeInTheDocument()
  })
})

describe('placement helpers', () => {
  it('moves an id and drops the control plane unless allowed', () => {
    expect(moveId(['a', 'b', 'c'], 2, 0)).toEqual(['c', 'a', 'b'])
    expect(payloadOrder(['a', 'control_plane'], 'never')).toEqual(['a'])
    expect(payloadOrder(['a', 'control_plane'], 'allow')).toEqual([
      'a',
      'control_plane',
    ])
  })
})
