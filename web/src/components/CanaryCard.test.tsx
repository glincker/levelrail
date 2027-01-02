import { Suspense } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { CanaryCard } from './CanaryCard'
import deploysEn from '../locales/en/deploys.json'
import type { Brand } from '../types/brand'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
  toastAction: (children: string, onClick: () => void) => ({
    children,
    onClick,
  }),
}))

vi.mock('../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: 'https://test.example/support',
    PrimaryColor: '#000000',
    LogoSVG: '',
    DocsURL: 'https://test.example/docs',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

// A dedicated instance with the real deploys.json resources loaded
// synchronously, not the app's lazyBackend-driven singleton (src/i18n):
// tests want deterministic, already-loaded translations, proof that the
// real JSON content (not a stub) renders through useTranslation.
const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderCard() {
  const queryClient = createTestQueryClient()
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={queryClient}>
        <Suspense fallback={<div>loading</div>}>
          <CanaryCard appName="demo-app" />
        </Suspense>
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('CanaryCard', () => {
  const fetchMock = vi.fn()

  beforeEach(() => {
    fetchMock.mockReset()
    vi.mocked(toast.add).mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('starts a canary with the image and weight', async () => {
    fetchMock.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({ active: true, image: 'nginx:2', weight: 25 })
            : json({ active: false, weight: 0 }),
        ),
    )

    const user = userEvent.setup()
    renderCard()
    await user.type(await screen.findByLabelText('Canary image'), 'nginx:2')
    const weight = screen.getByLabelText('Traffic %')
    await user.clear(weight)
    await user.type(weight, '25')
    await user.click(screen.getByRole('button', { name: 'Start canary' }))

    expect(
      await screen.findByText('Canary nginx:2 is receiving 25% of requests.'),
    ).toBeInTheDocument()
    const post = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
    )
    expect(JSON.parse((post?.[1] as RequestInit).body as string)).toEqual({
      image: 'nginx:2',
      weight: 25,
    })
  })

  it('sends nothing for an empty share or a bad stage list', async () => {
    fetchMock.mockImplementation(() =>
      Promise.resolve(json({ active: false, weight: 0 })),
    )
    const user = userEvent.setup()
    renderCard()
    await user.type(await screen.findByLabelText('Canary image'), 'nginx:2')
    await user.clear(screen.getByLabelText('Traffic %'))
    await user.click(screen.getByRole('button', { name: 'Start canary' }))
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Traffic share must be a whole number from 1 to 99.',
    )
    await user.type(screen.getByLabelText('Stages % (optional)'), '10,abc')
    await user.click(screen.getByRole('button', { name: 'Start canary' }))
    expect(screen.getByRole('alert')).toHaveTextContent('Stages must be')
    expect(
      fetchMock.mock.calls.some(
        ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
      ),
    ).toBe(false)
  })

  it('does not set an emptied share to 0 on a running canary', async () => {
    fetchMock.mockImplementation(() =>
      Promise.resolve(json({ active: true, image: 'nginx:2', weight: 10 })),
    )
    const user = userEvent.setup()
    renderCard()
    await user.clear(await screen.findByLabelText('Traffic %'))
    await user.click(screen.getByRole('button', { name: 'Set share' }))
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Traffic share must be a whole number from 0 to 99.',
    )
    expect(
      fetchMock.mock.calls.every(
        ([, init]) =>
          ((init as RequestInit | undefined)?.method ?? 'GET') === 'GET',
      ),
    ).toBe(true)
  })

  it('builds a git app from its branch and shows the build', async () => {
    fetchMock.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({
                active: false,
                weight: 0,
                git_ref: 'main',
                build: {
                  ref: 'main',
                  weight: 10,
                  started_at: '',
                  deploy_id: 'd',
                },
              })
            : json({ active: false, weight: 0, git_ref: 'main' }),
        ),
    )
    const user = userEvent.setup()
    renderCard()
    expect(await screen.findByLabelText('Branch, tag or commit')).toHaveValue(
      'main',
    )
    await user.click(
      screen.getByRole('button', { name: 'Build and start canary' }),
    )
    expect(await screen.findByText(/^Building main\./)).toBeInTheDocument()
    const post = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
    )
    expect(JSON.parse((post?.[1] as RequestInit).body as string)).toEqual({
      ref: 'main',
      weight: 10,
    })
  })

  it('promotes a running canary', async () => {
    fetchMock.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({ active: false, weight: 0 })
            : json({ active: true, image: 'nginx:2', weight: 10 }),
        ),
    )

    const user = userEvent.setup()
    renderCard()
    await user.click(await screen.findByRole('button', { name: 'Promote now' }))

    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith({
        title: 'Canary promoted, deploying.',
        type: 'success',
      })
    })
    expect(
      await screen.findByRole('button', { name: 'Start canary' }),
    ).toBeInTheDocument()
  })

  it('shows stage progress and the live comparison for a staged canary', async () => {
    fetchMock.mockResolvedValue(
      json({
        active: true,
        image: 'nginx:2',
        weight: 25,
        staged: true,
        stages: [10, 25, 50, 100],
        stage: 2,
        progress: {
          stage: 2,
          stage_count: 4,
          elapsed_secs: 30,
          interval_secs: 300,
          canary_requests: 120,
          canary_error_rate: 0.05,
          canary_p95_ms: 240,
          stable_requests: 900,
          stable_error_rate: 0.001,
          stable_p95_ms: 90,
          next: 'observing stage',
          breaching: true,
        },
      }),
    )

    renderCard()
    expect(await screen.findByText('Stage 2 of 4')).toBeInTheDocument()
    expect(screen.getByText('5.0%')).toBeInTheDocument()
    expect(screen.getByText('240 ms')).toBeInTheDocument()
    expect(
      screen.getByText('Breach: observing stage. Rolling back.'),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Promote now' }),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Abort' })).toBeInTheDocument()
  })

  it('starts a staged canary when stages are given', async () => {
    fetchMock.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({
                active: true,
                image: 'nginx:2',
                weight: 10,
                staged: true,
                stages: [10, 50],
                stage: 1,
              })
            : json({ active: false, weight: 0 }),
        ),
    )
    const user = userEvent.setup()
    renderCard()
    await user.type(await screen.findByLabelText('Canary image'), 'nginx:2')
    await user.type(screen.getByLabelText('Stages % (optional)'), '10,50')
    await user.click(screen.getByRole('button', { name: 'Start canary' }))

    await waitFor(() => {
      const post = fetchMock.mock.calls.find(
        ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
      )
      expect(JSON.parse((post?.[1] as RequestInit).body as string)).toEqual({
        image: 'nginx:2',
        stages: [10, 50],
      })
    })
  })

  describe('of a repository with several services', () => {
    const services = [
      { name: 'demo-web', service: 'web', from_git: true, active: false },
      { name: 'demo-api', service: 'api', from_git: true, active: false },
      {
        name: 'demo-game',
        service: 'game',
        from_git: true,
        active: false,
        reason: 'app is stopped',
      },
    ]

    beforeEach(() => {
      fetchMock.mockImplementation(() =>
        Promise.resolve(
          json({ active: false, weight: 0, git_ref: 'main', services }),
        ),
      )
    })

    it('starts the canary on the chosen service only', async () => {
      const user = userEvent.setup()
      renderCard()
      expect(
        await screen.findByRole('button', { name: 'web' }),
      ).toHaveAttribute('aria-pressed', 'true')
      await user.click(screen.getByRole('button', { name: 'api' }))
      await user.click(
        await screen.findByRole('button', { name: 'Build and start canary' }),
      )
      await waitFor(() => {
        const posts = fetchMock.mock.calls.filter(
          ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
        )
        expect(posts.map(([url]) => url as string)).toEqual([
          '/api/v1/apps/demo-api/canary',
        ])
      })
    })

    it('says why a service cannot take a canary', async () => {
      const user = userEvent.setup()
      renderCard()
      await user.click(await screen.findByRole('button', { name: 'game' }))
      expect(await screen.findByText(/app is stopped/)).toBeInTheDocument()
      expect(
        screen.queryByRole('button', { name: 'Build and start canary' }),
      ).not.toBeInTheDocument()
    })
  })

  it('offers cleanup on the toast when the server is full', async () => {
    fetchMock.mockImplementation(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({ error: 'full', code: 'node_capacity_critical' }, 507)
            : json({ active: false, weight: 0 }),
        ),
    )
    const user = userEvent.setup()
    renderCard()
    await user.type(await screen.findByLabelText('Canary image'), 'nginx:2')
    await user.click(screen.getByRole('button', { name: 'Start canary' }))
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith(
        expect.objectContaining({
          type: 'error',
          actionProps: expect.objectContaining({
            onClick: expect.any(Function) as unknown,
          }) as unknown,
        }),
      )
    })
  })
})
