import { Suspense } from 'react'
import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import {
  forgetViewedProject,
  rememberViewedProject,
} from '../lib/createProject'
import { CreateAppFromGitFields } from './CreateAppFromGitFields'
import { toast } from '@/components/ui/toast'
import { createTestQueryClient } from '@/test/testQueryClient'

const navigateMock = vi.fn()

// Stubbed so rendering the component doesn't require a real router: only
// useNavigate/Link are ever reached (GitRepoSourcePicker's "not connected"
// CTAs link to each provider's settings page), neither is asserted on
// here.
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigateMock,
    Link: ({
      children,
      to,
      className,
    }: {
      children?: ReactNode
      to?: string
      className?: string
    }) => (
      <a href={to} className={className}>
        {children}
      </a>
    ),
  }
})

// GitRepoSourcePicker itself (its provider status suspense queries, its
// repo/branch Select popups) is covered separately in
// GitRepoSourcePicker.test.tsx. Mocked here to a trio of test-only
// buttons so these tests can drive CreateAppFromGitFields' own submit
// sequencing (create app -> connect git source -> trigger build, the
// fix for the missing-git-source-row and missing-first-build bugs)
// without needing to open a real Select popup in jsdom.
vi.mock('./GitRepoSourcePicker', () => ({
  GitRepoSourcePicker: ({
    onSelect,
  }: {
    onSelect: (value: {
      provider: string
      repoUrl: string
      branch: string
      token?: string
      providerRef?: unknown
    }) => void
  }) => (
    <div>
      <button
        type="button"
        onClick={() => {
          onSelect({
            provider: 'github',
            repoUrl: 'https://github.com/example/gh-repo.git',
            branch: 'main',
            providerRef: { kind: 'github', owner: 'example', repo: 'gh-repo' },
          })
        }}
      >
        Pick GitHub repo (test)
      </button>
      <button
        type="button"
        onClick={() => {
          onSelect({
            provider: 'github',
            repoUrl: 'https://github.com/example/legacy-install.git',
            branch: 'main',
            providerRef: {
              kind: 'github',
              owner: 'example',
              repo: 'legacy-install',
            },
          })
        }}
      >
        Pick GitHub repo on a legacy install (test)
      </button>
      <button
        type="button"
        onClick={() => {
          onSelect({
            provider: 'gitlab',
            repoUrl: 'https://gitlab.example.com/acme/app.git',
            branch: 'main',
            providerRef: { kind: 'gitlab', connectionId: 'gc_gl', repo: '42' },
          })
        }}
      >
        Pick GitLab project (test)
      </button>
      <button
        type="button"
        onClick={() => {
          onSelect({
            provider: 'bitbucket',
            repoUrl: 'https://bitbucket.org/acme/app.git',
            branch: 'main',
            providerRef: {
              kind: 'bitbucket',
              connectionId: 'gc_bb',
              repo: 'acme/app',
            },
          })
        }}
      >
        Pick Bitbucket repo (test)
      </button>
      <button
        type="button"
        onClick={() => {
          onSelect({
            provider: 'gitea',
            repoUrl: 'https://git.example.com/acme/app.git',
            branch: 'main',
            providerRef: {
              kind: 'gitea',
              connectionId: 'gc_gi',
              repo: 'acme/app',
            },
          })
        }}
      >
        Pick Gitea repo (test)
      </button>
    </div>
  ),
}))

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
    webhook_url: '/api/v1/webhooks/git/demo-app',
    webhook_secret: 'wh_secret_abc',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function renderForm() {
  const queryClient = createTestQueryClient()
  const onCreated = vi.fn()
  render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <Suspense fallback={<div>loading</div>}>
          <CreateAppFromGitFields open onCreated={onCreated} />
        </Suspense>
      </QueryClientProvider>
    </AllI18n>,
  )
  return { onCreated }
}

function callsTo(
  fetchMock: ReturnType<typeof vi.fn>,
  url: string,
  method: string,
): { input: RequestInfo | URL; init?: RequestInit }[] {
  return fetchMock.mock.calls
    .map((call: unknown[]) => ({
      input: call[0] as RequestInfo | URL,
      init: call[1] as RequestInit | undefined,
    }))
    .filter(
      ({ input, init }) =>
        requestUrlOf(input) === url && (init?.method ?? 'GET') === method,
    )
}

describe('CreateAppFromGitFields preflight', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('checks what create would send and keeps the typed values', async () => {
    const sent: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (requestUrlOf(input) === '/api/v1/preflight') {
          sent.push(JSON.parse(init?.body as string))
        }
        return Promise.resolve(fakeJsonResponse({ checks: [] }))
      }),
    )
    renderForm()
    const user = userEvent.setup()
    await user.click(
      await screen.findByRole('button', { name: 'Pick GitHub repo (test)' }),
    )
    await user.click(
      screen.getByRole('button', { name: 'Check before creating' }),
    )
    await waitFor(() => {
      expect(sent).toEqual([
        expect.objectContaining({
          git_url: 'https://github.com/example/gh-repo.git',
          git_branch: 'main',
        }),
      ])
    })
  })
})

describe('CreateAppFromGitFields', () => {
  let fetchMock: ReturnType<typeof vi.fn>
  let buildAttempts: number
  // Only the "locked fields after a failed build" test needs the first
  // build attempt to fail; every other test wants a first-try success so
  // it can assert on the resulting navigation/toast without also
  // exercising the retry path.
  let failFirstBuild: boolean
  // Overridable per test: what POST /api/v1/build/detect responds with,
  // 'reject' simulating a network failure/timeout. Defaults to "nothing
  // detected" so every test that doesn't care about detection still
  // gets a harmless, resolved response.
  let detectResponse:
    | {
        detected: boolean
        framework_name?: string
        port?: number
        port_source?: string
      }
    | 'reject'

  beforeEach(() => {
    buildAttempts = 0
    failFirstBuild = false
    detectResponse = { detected: false }
    fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = requestUrlOf(input)
      const method = init?.method ?? 'GET'

      if (url === '/api/v1/apps' && method === 'POST') {
        return Promise.resolve(
          fakeJsonResponse(
            { name: 'demo-app', image: 'demo-app:pending-build', port: 3000 },
            201,
          ),
        )
      }
      if (url === '/api/v1/apps/demo-app/git-source' && method === 'PUT') {
        return Promise.resolve(fakeJsonResponse(fakeGitSourceResource(), 201))
      }
      if (
        url === '/api/v1/github-app/repos/example/gh-repo/use-as-source' &&
        method === 'POST'
      ) {
        return Promise.resolve(
          fakeJsonResponse(
            {
              ...fakeGitSourceResource({
                repo_url: 'https://github.com/example/gh-repo.git',
              }),
              webhook_registered: true,
            },
            201,
          ),
        )
      }
      if (
        url ===
          '/api/v1/github-app/repos/example/legacy-install/use-as-source' &&
        method === 'POST'
      ) {
        // The permission-denied degrade path (piece 2): an installation
        // that predates the App requesting repository_hooks:write still
        // gets a connected git source, just with webhook_registered:false
        // and a webhook_error explaining the manual fallback.
        return Promise.resolve(
          fakeJsonResponse(
            {
              ...fakeGitSourceResource({
                repo_url: 'https://github.com/example/legacy-install.git',
              }),
              webhook_registered: false,
              webhook_error:
                "this github app installation doesn't have permission to register webhooks yet",
            },
            201,
          ),
        )
      }
      if (
        url === '/api/v1/git-connections/gc_gl/use-as-source' &&
        method === 'POST'
      ) {
        return Promise.resolve(
          fakeJsonResponse(
            fakeGitSourceResource({
              repo_url: 'https://gitlab.example.com/acme/app.git',
            }),
            201,
          ),
        )
      }
      if (
        url === '/api/v1/git-connections/gc_bb/use-as-source' &&
        method === 'POST'
      ) {
        return Promise.resolve(
          fakeJsonResponse(
            fakeGitSourceResource({
              repo_url: 'https://bitbucket.org/acme/app.git',
            }),
            201,
          ),
        )
      }
      if (
        url === '/api/v1/git-connections/gc_gi/use-as-source' &&
        method === 'POST'
      ) {
        return Promise.resolve(
          fakeJsonResponse(
            fakeGitSourceResource({
              repo_url: 'https://git.example.com/acme/app.git',
            }),
            201,
          ),
        )
      }
      if (url === '/api/v1/build/detect' && method === 'POST') {
        if (detectResponse === 'reject') {
          return Promise.reject(new Error('network error'))
        }
        return Promise.resolve(fakeJsonResponse(detectResponse, 200))
      }
      if (url === '/api/v1/apps/demo-app/builds' && method === 'POST') {
        buildAttempts += 1
        if (failFirstBuild && buildAttempts === 1) {
          return Promise.resolve(
            fakeJsonResponse(
              { error: 'no credentials configured for this repository' },
              502,
            ),
          )
        }
        return Promise.resolve(fakeJsonResponse({ id: 'attempt-1' }, 200))
      }
      return Promise.reject(new Error(`unexpected fetch: ${method} ${url}`))
    })
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('keeps a failed git connect visible and lands on the source page', async () => {
    const serve = fetchMock as unknown as typeof fetch
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        url.endsWith('/use-as-source')
          ? Promise.resolve(
              fakeJsonResponse({ error: 'repository not found' }, 400),
            )
          : serve(url, init),
      ),
    )
    const toastAdd = vi.spyOn(toast, 'add')
    const user = userEvent.setup()
    const { onCreated } = renderForm()

    await screen.findByLabelText('Name')
    await user.click(
      screen.getByRole('button', { name: 'Pick GitHub repo (test)' }),
    )
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(onCreated).toHaveBeenCalledTimes(1)
    })
    expect(navigateMock).toHaveBeenLastCalledWith({
      to: '/apps/$name/source',
      params: { name: 'demo-app' },
    })
    expect(toastAdd).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 'warning',
        timeout: 0,
        description: expect.stringContaining('repository not found') as string,
      }),
    )
  })

  it('creates the app in the project being viewed', async () => {
    rememberViewedProject('prj_1')
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')
    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(callsTo(fetchMock, '/api/v1/apps', 'POST')).toHaveLength(1)
    })
    const [call] = callsTo(fetchMock, '/api/v1/apps', 'POST')
    expect(JSON.parse(call?.init?.body as string)).toMatchObject({
      project_id: 'prj_1',
    })
    forgetViewedProject('prj_1')
  })

  it('keeps the created port when a preset is picked after a failed build', async () => {
    failFirstBuild = true
    const serve = fetchMock as unknown as typeof fetch
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        url === '/api/v1/frameworks'
          ? Promise.resolve(
              fakeJsonResponse({
                frameworks: [
                  {
                    id: 'express',
                    name: 'Express',
                    icon: 'express',
                    build_type: 'railpack',
                    output_mode: 'server',
                    port: 8080,
                    health_path: '/health',
                    env_hints: [],
                    volumes: [],
                  },
                ],
              }),
            )
          : serve(url, init),
      ),
    )
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')
    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))
    await screen.findByText(/App created, but triggering the build failed/)

    await user.click(screen.getByRole('button', { name: /Express/ }))

    expect(screen.getByLabelText('Port')).toHaveValue(3000)
  })

  it('unlocks build fields after a failed build trigger and lets the user retry', async () => {
    failFirstBuild = true
    const user = userEvent.setup()
    const { onCreated } = renderForm()

    await screen.findByLabelText('Name')

    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/private-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await screen.findByText(/App created, but triggering the build failed/)

    // Identity fields (sent only by POST /api/v1/apps, step 1) stay
    // locked: the app record already exists, and a retry never resends
    // them (see buildInputFrom in CreateAppFromGitFields.tsx).
    expect(screen.getByLabelText('Name')).toBeDisabled()
    expect(screen.getByLabelText('Port')).toBeDisabled()

    // Build/git fields (resent on every retry) must be editable again,
    // otherwise "fix the fields above and submit again" has nothing to
    // act on.
    expect(screen.getByLabelText('Repository URL')).not.toBeDisabled()
    expect(screen.getByLabelText(/Branch, tag, or commit/)).not.toBeDisabled()

    await user.clear(screen.getByLabelText('Repository URL'))
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/fixed-repo.git',
    )

    await user.click(screen.getByRole('button', { name: 'Retry build' }))

    await waitFor(() => {
      expect(onCreated).toHaveBeenCalledTimes(1)
    })

    // The app record itself is never re-created: only the build retried.
    expect(callsTo(fetchMock, '/api/v1/apps', 'POST')).toHaveLength(1)
    expect(buildAttempts).toBe(2)

    // The git source connect call (generic endpoint, no provider picked)
    // only ever fires once: it already succeeded on the first submit, so
    // the retry (which only resubmits the build) must not register a
    // second webhook.
    expect(
      callsTo(fetchMock, '/api/v1/apps/demo-app/git-source', 'PUT'),
    ).toHaveLength(1)
  })

  // Bug 1: the GitHub wizard path used to create the app and
  // trigger a build without ever creating a git_source row, so no
  // webhook could ever match a future push. Bug 2: the GitLab/Bitbucket
  // settings-page paths wire the git source and webhook correctly but
  // never triggered a first build. All three providers now have their
  // own dedicated use-as-source route (GitHub's added by piece 2, the
  // same shape GitLab/Bitbucket already had), reached from the wizard
  // here, so both the connect call and the build call must happen for
  // every one of them, and the generic PUT .../git-source endpoint must
  // never also fire.
  it.each([
    {
      name: 'GitHub',
      pickButton: 'Pick GitHub repo (test)',
      connectURL: '/api/v1/github-app/repos/example/gh-repo/use-as-source',
    },
    {
      name: 'GitLab',
      pickButton: 'Pick GitLab project (test)',
      connectURL: '/api/v1/git-connections/gc_gl/use-as-source',
    },
    {
      name: 'Bitbucket',
      pickButton: 'Pick Bitbucket repo (test)',
      connectURL: '/api/v1/git-connections/gc_bb/use-as-source',
    },
    {
      name: 'Gitea',
      pickButton: 'Pick Gitea repo (test)',
      connectURL: '/api/v1/git-connections/gc_gi/use-as-source',
    },
  ])(
    'connects the git source via use-as-source for a $name pick, then triggers the build',
    async ({ pickButton, connectURL }) => {
      const user = userEvent.setup()
      const { onCreated } = renderForm()

      await screen.findByLabelText('Name')
      await user.click(screen.getByRole('button', { name: pickButton }))
      await user.type(screen.getByLabelText('Port'), '3000')

      await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

      await waitFor(() => {
        expect(onCreated).toHaveBeenCalledTimes(1)
      })

      const connectCalls = callsTo(fetchMock, connectURL, 'POST')
      expect(connectCalls).toHaveLength(1)
      const body = JSON.parse(connectCalls[0]?.init?.body as string) as {
        app_name: string
        branch: string
      }
      expect(body.app_name).toBe('demo-app')
      expect(body.branch).toBe('main')

      expect(
        callsTo(fetchMock, '/api/v1/apps/demo-app/builds', 'POST'),
      ).toHaveLength(1)
      expect(
        callsTo(fetchMock, '/api/v1/apps/demo-app/git-source', 'PUT'),
      ).toHaveLength(0)
    },
  )

  // The actual permission-degradation path this task cared most about:
  // an installation that predates the App requesting
  // repository_hooks:write still connects the git source (the operator
  // isn't left half-configured), and the UI surfaces the webhook URL and
  // secret to add by hand instead of silently pretending it auto-
  // registered, or failing the whole submit.
  it('still connects the source and shows the manual webhook banner when github denies webhook registration', async () => {
    const user = userEvent.setup()
    const { onCreated } = renderForm()

    await screen.findByLabelText('Name')
    await user.click(
      screen.getByRole('button', {
        name: 'Pick GitHub repo on a legacy install (test)',
      }),
    )
    await user.type(screen.getByLabelText('Port'), '3000')

    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(onCreated).toHaveBeenCalledTimes(1)
    })

    expect(
      callsTo(
        fetchMock,
        '/api/v1/github-app/repos/example/legacy-install/use-as-source',
        'POST',
      ),
    ).toHaveLength(1)
    expect(
      callsTo(fetchMock, '/api/v1/apps/demo-app/builds', 'POST'),
    ).toHaveLength(1)

    // The source is connected (build still runs, per the assertion
    // above); the degrade banner explains why auto-deploy needs a manual
    // step, using the backend's own webhook_error message.
    await screen.findByText(/doesn't have permission to register webhooks yet/)
    expect(screen.getByText('wh_secret_abc')).toBeInTheDocument()
  })

  it('says a taken name is taken before submit', async () => {
    const serve = fetchMock as unknown as typeof fetch
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        url === '/api/v1/apps/demo-app'
          ? Promise.resolve(fakeJsonResponse({ name: 'demo-app' }))
          : serve(url, init),
      ),
    )
    const user = userEvent.setup()
    renderForm()

    await user.type(await screen.findByLabelText('Name'), 'demo-app')

    expect(
      await screen.findByText('demo-app is already taken. Pick another name.'),
    ).toBeInTheDocument()
  })

  it('leaves the health check off by default', async () => {
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.click(screen.getByRole('button', { name: 'More options' }))
    expect(screen.queryByLabelText('Path')).not.toBeInTheDocument()

    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/private-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(callsTo(fetchMock, '/api/v1/apps', 'POST')).toHaveLength(1)
    })
    const body = JSON.parse(
      callsTo(fetchMock, '/api/v1/apps', 'POST')[0]?.init?.body as string,
    ) as { health?: unknown }
    expect(body.health).toBeUndefined()
  })

  it('sends the health check once the operator turns it on', async () => {
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.click(screen.getByRole('button', { name: 'More options' }))
    await user.click(
      screen.getByRole('switch', { name: 'Enable a health check' }),
    )
    await user.type(screen.getByLabelText('Path'), '/healthz')

    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/private-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(callsTo(fetchMock, '/api/v1/apps', 'POST')).toHaveLength(1)
    })
    const body = JSON.parse(
      callsTo(fetchMock, '/api/v1/apps', 'POST')[0]?.init?.body as string,
    ) as {
      health?: { readiness?: { path: string }; liveness?: { path: string } }
    }
    expect(body.health?.readiness?.path).toBe('/healthz')
    expect(body.health?.liveness?.path).toBe('/healthz')
  })

  it('shows the detected framework once repo and branch resolve, and sends it with the build trigger', async () => {
    detectResponse = { detected: true, framework_name: 'Node.js' }
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(screen.getByLabelText('Name'), 'demo-app')
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/private-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await screen.findByText('Detected: Node.js')

    await user.click(screen.getByRole('button', { name: 'Build and deploy' }))

    await waitFor(() => {
      expect(
        callsTo(fetchMock, '/api/v1/apps/demo-app/builds', 'POST'),
      ).toHaveLength(1)
    })
    const body = JSON.parse(
      callsTo(fetchMock, '/api/v1/apps/demo-app/builds', 'POST')[0]?.init
        ?.body as string,
    ) as { detected_framework?: string }
    expect(body.detected_framework).toBe('Node.js')
  })

  it('falls back to the manual picker with no error state when nothing is detected', async () => {
    detectResponse = { detected: false }
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/unsupported-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await waitFor(() => {
      expect(callsTo(fetchMock, '/api/v1/build/detect', 'POST')).toHaveLength(1)
    })
    expect(screen.queryByText(/^Detected:/)).not.toBeInTheDocument()
    // The manual build-type tabs are still there and usable, "Auto-detect"
    // (railpack) still selected by default.
    expect(screen.getByRole('tab', { name: 'Auto-detect' })).toHaveAttribute(
      'aria-selected',
      'true',
    )
  })

  it('degrades gracefully when the detect call itself fails or times out', async () => {
    detectResponse = 'reject'
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/slow-repo.git',
    )
    await user.type(screen.getByLabelText(/Branch, tag, or commit/), 'main')

    await waitFor(() => {
      expect(callsTo(fetchMock, '/api/v1/build/detect', 'POST')).toHaveLength(1)
    })
    // No crash, no lingering error banner, no detected badge: the wizard
    // stays exactly as usable as it was before detection ran.
    expect(screen.queryByText(/^Detected:/)).not.toBeInTheDocument()
    expect(screen.getByLabelText('Repository URL')).not.toBeDisabled()
  })
  it('fills an empty port from detection, drops it for a new branch, and keeps a typed one', async () => {
    detectResponse = {
      detected: false,
      port: 8081,
      port_source: 'from Dockerfile EXPOSE',
    }
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    const port = screen.getByLabelText('Port')
    const branch = screen.getByLabelText(/Branch, tag, or commit/)
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/app.git',
    )
    await user.type(branch, 'main')

    await screen.findByText('Filled from EXPOSE in your Dockerfile')
    expect(port).toHaveValue(8081)

    detectResponse = { detected: false }
    await user.type(branch, '2')
    expect(port).toHaveValue(null)
    expect(screen.queryByText(/^Filled from/)).not.toBeInTheDocument()

    await user.type(port, '5000')
    detectResponse = {
      detected: false,
      port: 8081,
      port_source: 'from Dockerfile EXPOSE',
    }
    await user.type(branch, '3')
    await waitFor(() => {
      const bodies = callsTo(fetchMock, '/api/v1/build/detect', 'POST').map(
        ({ init }) => init?.body as string,
      )
      expect(bodies.some((body) => body.includes('main23'))).toBe(true)
    })
    expect(port).toHaveValue(5000)
    expect(screen.queryByText(/^Filled from/)).not.toBeInTheDocument()
  })

  it('keeps the raw repo fields while typing, and folds them into a summary once the picker supplies the repo', async () => {
    detectResponse = { detected: false }
    const user = userEvent.setup()
    renderForm()

    await screen.findByLabelText('Name')
    await user.type(
      screen.getByLabelText('Repository URL'),
      'https://github.com/example/app.git',
    )
    expect(screen.getByLabelText('Repository URL')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()

    await user.click(screen.getByText('Pick GitHub repo (test)'))

    const edit = await screen.findByRole('button', { name: 'Edit' })
    expect(screen.queryByLabelText('Repository URL')).toBeNull()
    await user.click(edit)
    expect(screen.getByLabelText('Repository URL')).toBeInTheDocument()
  })
})
