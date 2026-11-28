import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import deploysEn from '../../locales/en/deploys.json'
import buildCenterEn from '../../locales/en/buildCenter.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RunnersPanel } from './RunnersPanel'
import { RunnerChip } from './RunnerChip'
import { RunnerPreferenceCard } from './RunnerPreferenceCard'
import { validateRunnerMode } from '../../lib/buildRunnerFormat'
import type { BuildRunner } from '../../queries/buildRunners'

const canDeploy = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useCanDeploy', () => ({
  useCanDeploy: () => canDeploy.value,
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => false }))
vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys', 'buildCenter'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn, buildCenter: buildCenterEn } },
  interpolation: { escapeValue: false },
})

function wrap(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

const controlPlane: BuildRunner = {
  id: 'local',
  name: 'Control plane',
  kind: 'control_plane',
  status: 'busy',
  health: 'ok',
  slots_used: 1,
  slots_total: 4,
  waiting: 2,
  load: 0.5,
  pressure: 'none',
  architecture: 'arm64',
  cpu_cores: 8,
  labels: null,
  last_build_at: '2026-11-15T10:00:00Z',
  last_build_app: 'web',
  last_build_status: 'succeeded',
  cache_bytes: 2048,
}
const node: BuildRunner = {
  ...controlPlane,
  id: 'n1',
  name: 'builder-1',
  kind: 'node',
  status: 'pressure',
  cache_bytes: undefined,
  labels: ['gpu'],
}

function mockFetch(handler: (url: string, init?: RequestInit) => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(handler(url, init)),
    ),
  )
}
const ok = (body: unknown) =>
  new Response(JSON.stringify(body), { status: 200 })

afterEach(() => {
  vi.unstubAllGlobals()
  canDeploy.value = true
})

describe('RunnersPanel', () => {
  it('renders one card per runner with capacity, status and labels', async () => {
    mockFetch(() =>
      ok({ strategy: 'least_loaded', runners: [controlPlane, node] }),
    )
    wrap(<RunnersPanel />)
    expect(await screen.findAllByTestId('runner-card')).toHaveLength(2)
    expect(screen.getByText('Strategy: least loaded')).toBeInTheDocument()
    expect(screen.getAllByText('1 of 4 slots (25%)')).toHaveLength(2)
    expect(screen.getAllByText('2 waiting')).toHaveLength(2)
    expect(screen.getByText('Under pressure')).toBeInTheDocument()
    expect(screen.getByText('gpu')).toBeInTheDocument()
    expect(screen.getByText(/Build cache/)).toBeInTheDocument()
    const bars = screen.getAllByRole('progressbar')
    expect(bars[0]).toHaveAttribute('aria-valuenow', '25')
  })

  it('shows the farm summary card above the runners', async () => {
    mockFetch((url) =>
      url.endsWith('/farm')
        ? ok({
            hours: 24,
            slots_total: 4,
            builds: 12,
            builds_per_hour: 0.5,
            wait_p50_seconds: 3,
            wait_p95_seconds: 41,
            cache_hit_ratio: 0.75,
            cache_known: true,
            peak_slots: 2.5,
            buckets: [
              {
                start: '2026-11-22T09:00:00Z',
                builds: 4,
                avg_slots: 2.5,
                wait_p95_seconds: 9,
              },
              {
                start: '2026-11-22T10:00:00Z',
                builds: 8,
                avg_slots: 1,
                wait_p95_seconds: 41,
              },
            ],
          })
        : ok({ strategy: 'first', runners: [controlPlane] }),
    )
    wrap(<RunnersPanel />)
    const card = await screen.findByTestId('farm-summary')
    expect(card).toHaveTextContent('12 builds, 0.5 per hour')
    expect(card).toHaveTextContent('41 s')
    expect(card).toHaveTextContent('75%')
    expect(card).toHaveTextContent('2.5 of 4 per node')
    window.localStorage.clear()
  })

  it('offers a dismissible add-node link when only the control plane exists', async () => {
    mockFetch(() => ok({ strategy: 'first', runners: [controlPlane] }))
    wrap(<RunnersPanel />)
    expect(
      await screen.findByRole('link', { name: 'Add a build node' }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Strategy:/)).not.toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'Dismiss the build node suggestion' }),
    )
    expect(
      screen.queryByRole('link', { name: 'Add a build node' }),
    ).not.toBeInTheDocument()
    window.localStorage.clear()
  })

  it('renders one compact line per runner when idle', async () => {
    mockFetch(() => ok({ strategy: 'first', runners: [controlPlane] }))
    wrap(<RunnersPanel compact />)
    expect(await screen.findAllByTestId('runner-strip-item')).toHaveLength(1)
    expect(screen.queryByTestId('runner-card')).not.toBeInTheDocument()
    window.localStorage.clear()
  })

  it.each([[[]], [null]])('shows no cards for %j runners', async (runners) => {
    mockFetch(() => ok({ strategy: 'first', runners }))
    wrap(<RunnersPanel />)
    expect(await screen.findByText('Build runners')).toBeInTheDocument()
    expect(screen.queryByTestId('runner-card')).not.toBeInTheDocument()
  })

  it('shows a skeleton while loading and an error with retry', async () => {
    let calls = 0
    mockFetch(() => {
      calls += 1
      return calls === 1
        ? new Response('boom', { status: 500 })
        : ok({ strategy: 'first', runners: [controlPlane, node] })
    })
    wrap(<RunnersPanel />)
    expect(screen.getByRole('status')).toBeInTheDocument()
    await userEvent.click(await screen.findByRole('button', { name: 'Reload' }))
    expect(await screen.findAllByTestId('runner-card')).toHaveLength(2)
  })
})

describe('RunnerChip', () => {
  it('shows the runner and queue wait', () => {
    wrap(
      <RunnerChip
        info={{
          runner_name: 'builder-1',
          runner_reason: 'least loaded',
          queue_wait_ms: 4200,
        }}
      />,
    )
    expect(screen.getByText('Built on builder-1')).toBeInTheDocument()
    expect(screen.getByText('Queued 4s')).toBeInTheDocument()
  })

  it('renders nothing when the fields are absent', () => {
    const { container } = wrap(<RunnerChip info={{ queue_wait_ms: 0 }} />)
    expect(container).toBeEmptyDOMElement()
    const none = wrap(<RunnerChip info={null} />)
    expect(none.container).toBeEmptyDOMElement()
  })
})

describe('RunnerPreferenceCard', () => {
  function prefFetch(sent: { body?: string; method?: string }[]) {
    mockFetch((url, init) => {
      if (url.includes('/builds/runners')) {
        return ok({ strategy: 'first', runners: [controlPlane, node] })
      }
      if (init?.method === 'PUT' || init?.method === 'DELETE') {
        sent.push({
          body: init.body as string | undefined,
          method: init.method,
        })
        if (
          init.method === 'PUT' &&
          typeof init.body === 'string' &&
          init.body.includes('"pinned":true')
        ) {
          return new Response(JSON.stringify({ error: 'node is draining' }), {
            status: 400,
          })
        }
        return ok({ app: 'web', node_id: 'n1', pinned: false, labels: ['gpu'] })
      }
      return ok({ app: 'web', node_id: '', pinned: false, labels: [] })
    })
  }

  it('saves the node and labels with PUT', async () => {
    const sent: { body?: string; method?: string }[] = []
    prefFetch(sent)
    wrap(<RunnerPreferenceCard appName="web" />)
    await screen.findByRole('option', { name: 'Specific builder' })
    await userEvent.selectOptions(screen.getByLabelText('Run on'), 'node')
    await userEvent.selectOptions(screen.getByLabelText('Build node'), 'n1')
    await userEvent.type(screen.getByLabelText('Labels'), 'gpu')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(sent[0]?.method).toBe('PUT')
    })
    expect(JSON.parse(sent[0]?.body ?? '{}')).toEqual({
      mode: 'node',
      node_id: 'n1',
      pinned: false,
      labels: ['gpu'],
    })
  })

  it('shows the server error verbatim', async () => {
    prefFetch([])
    wrap(<RunnerPreferenceCard appName="web" />)
    await screen.findByRole('option', { name: 'Specific builder' })
    await userEvent.selectOptions(screen.getByLabelText('Run on'), 'node')
    await userEvent.selectOptions(screen.getByLabelText('Build node'), 'n1')
    await userEvent.click(
      screen.getByRole('switch', { name: 'Only this builder' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'node is draining',
    )
  })

  it('sends control plane mode with no builder', async () => {
    const sent: { body?: string; method?: string }[] = []
    prefFetch(sent)
    wrap(<RunnerPreferenceCard appName="web" />)
    await screen.findByRole('option', { name: 'Control plane only' })
    await userEvent.selectOptions(
      screen.getByLabelText('Run on'),
      'control_plane',
    )
    expect(screen.queryByLabelText('Build node')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(sent[0]?.method).toBe('PUT')
    })
    expect(JSON.parse(sent[0]?.body ?? '{}')).toEqual({
      mode: 'control_plane',
      node_id: '',
      pinned: false,
      labels: [],
    })
  })

  it('blocks saving a specific builder without a builder picked', async () => {
    prefFetch([])
    wrap(<RunnerPreferenceCard appName="web" />)
    await screen.findByRole('option', { name: 'Specific builder' })
    await userEvent.selectOptions(screen.getByLabelText('Run on'), 'node')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(validateRunnerMode('node', '')).toBe('nodeNeeded')
    expect(validateRunnerMode('control_plane', '')).toBeNull()
  })

  it('disables the controls without deploy ability', async () => {
    canDeploy.value = false
    prefFetch([])
    wrap(<RunnerPreferenceCard appName="web" />)
    expect(await screen.findByLabelText('Run on')).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(
      screen.getByText('You need deploy access to change this.'),
    ).toBeInTheDocument()
  })
})
