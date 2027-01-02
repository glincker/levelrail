import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import previewsEn from '@/locales/en/previews.json'
import { PreviewEnvironmentsCard } from './PreviewEnvironmentsCard'
import type { AppDetail } from '../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      params,
    }: {
      children: React.ReactNode
      params?: { name: string }
    }) => <a href={`/apps/${params?.name ?? ''}/logs`}>{children}</a>,
  }
})

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['previews'],
  defaultNS: 'previews',
  resources: { en: { previews: previewsEn } },
  interpolation: { escapeValue: false },
})

function requestUrlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function fakeJsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function fakeGitSourceResource(overrides: Record<string, unknown> = {}) {
  return {
    service_name: 'demo-app',
    repo_url: 'https://example.com/repo.git',
    branch: 'main',
    build_type: 'railpack',
    has_token: false,
    webhook_url: '/api/v1/webhooks/github/demo-app',
    preview_enabled: false,
    post_pr_comments: false,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

const app: AppDetail = {
  name: 'demo-app',
  image: 'demo-app:latest',
  port: 3000,
  strategy: 'rolling',
  bind_address: 'private',
  replicas: 1,
  suspended: false,
  env_dirty: false,
}

function renderCard() {
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={testI18n}>
        <PreviewEnvironmentsCard app={app} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('PreviewEnvironmentsCard', () => {
  let fetchMock: ReturnType<typeof vi.fn>
  let previewEnabled: boolean
  let postPRComments: boolean
  let gitSourceConnected: boolean
  let staleFixture: boolean
  let previewsFail: boolean
  let ephemeralDatabasesFixture: unknown[]
  let gatedFlag: boolean | undefined
  let gateFixture: { gate_basic_auth: boolean; gate_password_set: boolean }

  beforeEach(() => {
    previewEnabled = false
    postPRComments = false
    gitSourceConnected = true
    staleFixture = false
    previewsFail = false
    ephemeralDatabasesFixture = []
    gatedFlag = undefined
    gateFixture = { gate_basic_auth: true, gate_password_set: true }
    fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = requestUrlOf(input)
      const method = init?.method ?? 'GET'

      if (url === '/api/v1/apps/demo-app/git-source' && method === 'GET') {
        if (!gitSourceConnected) {
          return Promise.resolve(fakeJsonResponse({ error: 'not found' }, 404))
        }
        return Promise.resolve(
          fakeJsonResponse(
            fakeGitSourceResource({
              preview_enabled: previewEnabled,
              post_pr_comments: postPRComments,
            }),
            200,
          ),
        )
      }
      if (
        url === '/api/v1/apps/demo-app/preview-settings' &&
        method === 'PUT'
      ) {
        const body = JSON.parse(init?.body as string) as {
          enabled?: boolean
          post_pr_comments?: boolean
        }
        if (body.enabled !== undefined) previewEnabled = body.enabled
        if (body.post_pr_comments !== undefined)
          postPRComments = body.post_pr_comments
        return Promise.resolve(
          fakeJsonResponse(
            { enabled: previewEnabled, post_pr_comments: postPRComments },
            200,
          ),
        )
      }
      if (url === '/api/v1/apps/demo-app/previews' && method === 'GET') {
        if (previewsFail) {
          return Promise.resolve(fakeJsonResponse({ error: 'boom' }, 500))
        }
        return Promise.resolve(
          fakeJsonResponse(
            previewEnabled
              ? [
                  {
                    pr_number: 42,
                    preview_app_id: 'demo-app-pr-42',
                    branch: 'feature-x',
                    head_sha: 'abc123',
                    domain: 'pr-42.demo-app.example.com',
                    gated: gatedFlag,
                    status: 'active',
                    created_at: '2026-01-01T00:00:00Z',
                    updated_at: '2026-01-01T00:00:00Z',
                    stale: staleFixture,
                    ephemeral_databases: ephemeralDatabasesFixture,
                  },
                ]
              : [],
            200,
          ),
        )
      }
      if (url === '/api/v1/apps/demo-app/preview-policy' && method === 'GET') {
        return Promise.resolve(fakeJsonResponse(gateFixture, 200))
      }
      if (
        url === '/api/v1/apps/demo-app/previews/42/teardown' &&
        method === 'POST'
      ) {
        return Promise.resolve(fakeJsonResponse(null, 200))
      }
      if (url === '/api/v1/previews/sweep' && method === 'POST') {
        return Promise.resolve(fakeJsonResponse({ swept: 1 }, 200))
      }
      return Promise.reject(new Error(`unexpected fetch: ${method} ${url}`))
    })
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('disables the toggle until a git source is connected', async () => {
    gitSourceConnected = false
    renderCard()

    const toggle = await screen.findByRole('switch', {
      name: 'Preview environments enabled',
    })
    expect(toggle).toHaveAttribute('aria-disabled', 'true')
  })

  it('enables previews and shows the active preview list', async () => {
    const user = userEvent.setup()
    renderCard()

    const toggle = await screen.findByRole('switch', {
      name: 'Preview environments enabled',
    })
    await waitFor(() => {
      expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
    })

    await user.click(toggle)

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([input, init]) =>
            requestUrlOf(input as RequestInfo) ===
              '/api/v1/apps/demo-app/preview-settings' &&
            (init as RequestInit)?.method === 'PUT',
        ),
      ).toBe(true)
    })

    await screen.findByText('PR #42')
    expect(screen.getByText('feature-x')).toBeInTheDocument()
    expect(screen.getByText(/^Created/)).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: /pr-42\.demo-app\.example\.com/ }),
    ).toHaveAttribute('href', 'https://pr-42.demo-app.example.com')
  })

  it('tears down a preview on button click', async () => {
    previewEnabled = true
    const user = userEvent.setup()
    renderCard()

    await screen.findByText('PR #42')
    await user.click(screen.getByRole('button', { name: /tear down/i }))
    const dialog = await screen.findByRole('dialog')
    expect(
      fetchMock.mock.calls.some(([input]) =>
        requestUrlOf(input as RequestInfo).endsWith('/teardown'),
      ),
    ).toBe(false)
    await user.click(
      within(dialog).getByRole('button', { name: previewsEn.teardown.button }),
    )

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([input, init]) =>
            requestUrlOf(input as RequestInfo) ===
              '/api/v1/apps/demo-app/previews/42/teardown' &&
            (init as RequestInit)?.method === 'POST',
        ),
      ).toBe(true)
    })
  })

  it('shows an ephemeral database row with its live status', async () => {
    previewEnabled = true
    ephemeralDatabasesFixture = [
      {
        source_key: 'main',
        database_name: 'demo-app-pr-42-db-main',
        engine: 'postgres',
        version: '16',
        status: 'provisioned',
        ready: { label: 'Healthy', variant: 'success' },
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
    ]
    renderCard()

    await screen.findByText('PR #42')
    expect(screen.getByText('demo-app-pr-42-db-main')).toBeInTheDocument()
    expect(screen.getByText('Healthy')).toBeInTheDocument()
  })

  it('shows a teardown-failed badge for an ephemeral database that could not be removed', async () => {
    previewEnabled = true
    ephemeralDatabasesFixture = [
      {
        source_key: 'main',
        database_name: 'demo-app-pr-42-db-main',
        engine: 'postgres',
        version: '16',
        status: 'teardown_failed',
        status_reason: 'remove container: engine temporarily unavailable',
        ready: { label: 'Healthy', variant: 'success' },
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
    ]
    renderCard()

    await screen.findByText('PR #42')
    expect(screen.getByText('Teardown failed')).toBeInTheDocument()
  })

  it('shows a stale badge and sweep button for a stale preview, and sweeps on click', async () => {
    previewEnabled = true
    staleFixture = true
    const user = userEvent.setup()
    renderCard()

    await screen.findByText('PR #42')
    expect(screen.getByText('Stale')).toBeInTheDocument()

    await user.click(
      screen.getByRole('button', { name: /sweep stale previews/i }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByText(previewsEn.sweep.allApps),
    ).toBeInTheDocument()
    await user.click(
      within(dialog).getByRole('button', { name: previewsEn.sweep.confirm }),
    )

    await waitFor(() => {
      expect(
        fetchMock.mock.calls.some(
          ([input, init]) =>
            requestUrlOf(input as RequestInfo) === '/api/v1/previews/sweep' &&
            (init as RequestInit)?.method === 'POST',
        ),
      ).toBe(true)
    })
  })

  it('omits the stale badge and sweep button when no preview is stale', async () => {
    previewEnabled = true
    staleFixture = false
    renderCard()

    await screen.findByText('PR #42')
    expect(screen.queryByText('Stale')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /sweep stale previews/i }),
    ).not.toBeInTheDocument()
  })

  it('hides the PR comments toggle until previews are enabled', async () => {
    renderCard()

    await screen.findByRole('switch', { name: 'Preview environments enabled' })
    expect(
      screen.queryByRole('switch', {
        name: 'Preview environment PR comments and status checks enabled',
      }),
    ).not.toBeInTheDocument()
  })

  it('toggles PR comments and status checks independently of the enabled toggle', async () => {
    previewEnabled = true
    const user = userEvent.setup()
    renderCard()

    const toggle = await screen.findByRole('switch', {
      name: 'Preview environment PR comments and status checks enabled',
    })
    await user.click(toggle)

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(
        ([input, init]) =>
          requestUrlOf(input as RequestInfo) ===
            '/api/v1/apps/demo-app/preview-settings' &&
          (init as RequestInit)?.method === 'PUT',
      )
      expect(call).toBeDefined()
      const body = JSON.parse((call?.[1] as RequestInit).body as string) as {
        enabled?: boolean
        post_pr_comments?: boolean
      }
      expect(body.post_pr_comments).toBe(true)
      expect(body.enabled).toBeUndefined()
    })
  })

  it('shows the app-wide gate state on a preview with a domain', async () => {
    const user = userEvent.setup()
    renderCard()
    const toggle = await screen.findByRole('switch', {
      name: 'Preview environments enabled',
    })
    await waitFor(() => {
      expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
    })
    await user.click(toggle)
    expect(await screen.findByText('Basic auth on')).toBeInTheDocument()
  })

  it('shows Public when the gate is off', async () => {
    previewEnabled = true
    gateFixture = { gate_basic_auth: false, gate_password_set: false }
    renderCard()
    expect(await screen.findByText('Public')).toBeInTheDocument()
  })

  it('reads the per-preview flag over the app policy when gated', async () => {
    previewEnabled = true
    gatedFlag = true
    gateFixture = { gate_basic_auth: false, gate_password_set: false }
    renderCard()
    expect(await screen.findByText('Basic auth on')).toBeInTheDocument()
  })

  it('shows Public for an open preview even if the policy gate is on', async () => {
    previewEnabled = true
    gatedFlag = false
    renderCard()
    expect(await screen.findByText('Public')).toBeInTheDocument()
  })

  it('falls back to the policy when the flag is absent', async () => {
    previewEnabled = true
    gatedFlag = undefined
    gateFixture = { gate_basic_auth: true, gate_password_set: false }
    renderCard()
    expect(await screen.findByText('Gate needs a password')).toBeInTheDocument()
  })
  it('reports a failed preview list instead of an empty one', async () => {
    previewEnabled = true
    previewsFail = true
    renderCard()
    expect(await screen.findByTestId('api-error-alert')).toBeInTheDocument()
  })
})
