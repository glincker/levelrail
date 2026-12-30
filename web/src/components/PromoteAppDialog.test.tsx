import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { UserEvent } from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PromoteAppDialog } from './PromoteAppDialog'
import { toast } from '@/components/ui/toast'
import type { AppListEntry } from '../types/appDetail'
import type { EnvironmentResource } from '../types/environment'
import type { PromotePreviewResource } from '../types/promote'
import { createTestQueryClient } from '@/test/testQueryClient'
import envDialogsEn from '../locales/en/envDialogs.json'
import smartDeployEn from '../locales/en/smartDeploy.json'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  Link: () => null,
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['envDialogs', 'smartDeploy'],
  defaultNS: 'envDialogs',
  resources: { en: { envDialogs: envDialogsEn, smartDeploy: smartDeployEn } },
  interpolation: { escapeValue: false },
})

// The JSON body of the first POST the mocked fetch received.
function postedBody(fetchMock: ReturnType<typeof vi.fn>): unknown {
  const calls = fetchMock.mock.calls as [unknown, RequestInit | undefined][]
  const post = calls.find(([, init]) => init?.method === 'POST')
  if (!post || typeof post[1]?.body !== 'string') return undefined
  return JSON.parse(post[1].body) as unknown
}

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

// Same route-table stub GitRepoSourcePicker.test.tsx already uses: each
// test states which endpoints it needs and what they return, keyed on
// path only (query strings are stripped since promote/preview varies its
// `target` param across assertions and the fetch calls are inspected
// separately via fetchMock.mock.calls).
function mockFetchRoutes(
  routes: Record<string, () => Promise<Response>>,
): ReturnType<typeof vi.fn> {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrlOf(input)
    const method = init?.method ?? 'GET'
    const path = url.split('?')[0]
    const handler = routes[`${method} ${path}`]
    if (handler) return handler()
    return Promise.reject(new Error(`unexpected fetch: ${method} ${url}`))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function jsonRoute(body: unknown, status = 200): () => Promise<Response> {
  return () => Promise.resolve(fakeJsonResponse(body, status))
}

// Scoped to ui/select.tsx's own SelectItem markup (data-slot="select-item")
// rather than a plain screen.getByText: PromoteAppDialog also renders the
// preview panel's "Target: <app>" line with the same app name once a
// preview loads, so a text-only lookup is ambiguous the moment both are
// on screen at once.
function selectOptionByText(text: string): Element {
  const items = Array.from(
    document.body.querySelectorAll('[data-slot="select-item"]'),
  )
  const match = items.find((el) => el.textContent?.trim() === text)
  if (!match) throw new Error(`no select option with text "${text}"`)
  return match
}

function selectOptionTexts(): string[] {
  return Array.from(
    document.body.querySelectorAll('[data-slot="select-item"]'),
  ).map((el) => el.textContent?.trim() ?? '')
}

function triggerById(id: string): Element {
  const el = document.body.querySelector(`#${id}`)
  if (!el) throw new Error(`no trigger with id ${id}`)
  return el
}

// Opens via fireEvent (a plain synthetic click, unaffected by base-ui's
// pointer-events:none guard during popup positioning) then picks via
// userEvent (whose fuller hover/focus simulation is what actually gets
// base-ui's Select.Item to commit a selection in jsdom; a bare
// fireEvent.click on the item is a no-op there). Retries the whole
// open+pick pair since base-ui can occasionally drop the interaction
// under concurrent test-file load, the same shape GitRepoSourcePicker.
// test.tsx's own pickOption documents.
async function pickOption(
  user: UserEvent,
  triggerId: string,
  optionText: string,
) {
  const maxAttempts = 5
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    fireEvent.click(triggerById(triggerId))
    try {
      await user.click(selectOptionByText(optionText))
      return
    } catch (err) {
      if (attempt === maxAttempts) throw err
      await new Promise((resolve) => setTimeout(resolve, 20))
    }
  }
}

async function chooseEnvironment(user: UserEvent, name: string) {
  await user.click(await screen.findByRole('radio', { name: new RegExp(name) }))
}

function openAdvanced() {
  fireEvent.click(screen.getByRole('button', { name: 'Advanced' }))
}

const stagingEnv: EnvironmentResource = {
  id: 'env-staging',
  project_id: 'proj1',
  name: 'staging',
  protected: false,
  created_at: '2026-01-01T00:00:00Z',
}

const prodEnv: EnvironmentResource = {
  id: 'env-prod',
  project_id: 'proj1',
  name: 'prod',
  protected: false,
  created_at: '2026-01-01T00:00:00Z',
}

const environments: EnvironmentResource[] = [stagingEnv, prodEnv]

function fakeApp(overrides: Partial<AppListEntry>): AppListEntry {
  return {
    name: 'app',
    image: 'ghcr.io/acme/app:latest',
    port: 3000,
    strategy: 'rolling',
    replicas: 1,
    bind_address: 'private',
    suspended: false,
    env_dirty: false,
    status: { label: 'Running', variant: 'success' },
    ...overrides,
  }
}

const apps: AppListEntry[] = [
  fakeApp({ name: 'web', project_id: 'proj1', environment_id: 'env-dev' }),
  fakeApp({
    name: 'web-staging',
    project_id: 'proj1',
    environment_id: 'env-staging',
  }),
  fakeApp({
    name: 'web-prod',
    project_id: 'proj1',
    environment_id: 'env-prod',
  }),
  // Different project: never a candidate, even if tagged staging.
  fakeApp({
    name: 'other-staging',
    project_id: 'proj2',
    environment_id: 'env-staging',
  }),
]

function fakePreview(targetApp: string): PromotePreviewResource {
  return {
    source_app: 'web',
    target_app: targetApp,
    environment: stagingEnv,
    from: { app_name: 'web', image: 'ghcr.io/acme/app:v2' },
    to: { app_name: targetApp, image: 'ghcr.io/acme/app:v1' },
    changes: [
      {
        field: 'image',
        from: 'ghcr.io/acme/app:v1',
        to: 'ghcr.io/acme/app:v2',
      },
    ],
    unsnapshotted_fields: [],
    note: '',
  }
}

function renderDialog() {
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <PromoteAppDialog appName="web" projectId="proj1" />
    </QueryClientProvider>,
  )
}

// The last matching call, not the first: react-query refires this query
// on every environmentId/target change, so an early "to=..." call with no
// target yet is still sitting in fetchMock.mock.calls once a target is
// picked afterward.
function findPreviewCallUrl(
  fetchMock: ReturnType<typeof vi.fn>,
): string | undefined {
  const calls = fetchMock.mock.calls.filter(([input]) =>
    requestUrlOf(input as RequestInfo | URL).includes('/promote/preview'),
  )
  const last = calls.at(-1)
  return last ? requestUrlOf(last[0] as RequestInfo | URL) : undefined
}

describe('PromoteAppDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('preselects the next environment and promotes it with one click', async () => {
    const toastAdd = vi.spyOn(toast, 'add')
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute([
        fakeApp({
          name: 'web',
          project_id: 'proj1',
          environment_id: 'env-staging',
        }),
        fakeApp({
          name: 'web-prod',
          project_id: 'proj1',
          environment_id: 'env-prod',
        }),
      ]),
      'GET /api/v1/apps/web/promote/preview': jsonRoute(
        fakePreview('web-prod'),
      ),
      'POST /api/v1/apps/web/promote': jsonRoute({
        name: 'web-prod',
        image: 'ghcr.io/acme/app:v2',
      }),
    })
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))

    expect(await screen.findByRole('radio', { name: /prod/ })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    const submit = screen.getByRole('button', { name: 'Promote' })
    await waitFor(() => {
      expect(submit).toBeEnabled()
    })
    fireEvent.click(submit)

    await waitFor(() => {
      expect(postedBody(fetchMock)).toMatchObject({
        to: 'env-prod',
      })
    })
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({
          actionProps: expect.objectContaining({
            children: 'Watch deploy',
          }) as unknown,
        }),
      )
    })
  })

  it('schedules without overrides during a freeze and lists what is pending', async () => {
    const scheduled = {
      id: 'sdep_1',
      service_name: 'web-staging',
      kind: 'promote',
      image: 'ghcr.io/acme/app:v2',
      run_at: '2099-01-01T03:00:00Z',
      status: 'pending',
      created_at: '2026-01-01T00:00:00Z',
    }
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute(apps),
      'GET /api/v1/apps/web/promote/preview': jsonRoute({
        ...fakePreview('web-staging'),
        frozen: true,
      }),
      'GET /api/v1/apps/web-staging/scheduled-deploys': jsonRoute([scheduled]),
      'DELETE /api/v1/apps/web-staging/scheduled-deploys/sdep_1':
        jsonRoute(scheduled),
      'POST /api/v1/apps/web/promote': jsonRoute({ scheduled }, 202),
    })
    const user = userEvent.setup()
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))
    await chooseEnvironment(user, 'staging')
    const pending = await screen.findByRole('region', {
      name: 'Scheduled promotions onto web-staging',
    })
    await user.click(within(pending).getByRole('button', { name: 'Cancel' }))
    expect(
      fetchMock.mock.calls.some(
        ([, init]) => (init as RequestInit | undefined)?.method === 'DELETE',
      ),
    ).toBe(true)

    expect(screen.getByRole('button', { name: 'Promote' })).toBeDisabled()
    await user.click(
      screen.getByRole('checkbox', { name: 'Schedule for later' }),
    )
    fireEvent.change(screen.getByLabelText('Deploy at'), {
      target: { value: '2099-01-01T03:00' },
    })
    await user.click(screen.getByRole('button', { name: 'Schedule promotion' }))
    await waitFor(() => {
      expect(postedBody(fetchMock)).toEqual({
        to: 'env-staging',
        confirm: false,
        run_at: new Date('2099-01-01T03:00').toISOString(),
      })
    })
  })

  it('offers only apps tagged with the picked environment in this project, excludes the app being promoted, plus auto-detect', async () => {
    mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute(apps),
      'GET /api/v1/apps/web/promote/preview': jsonRoute(
        fakePreview('web-staging'),
      ),
    })
    const user = userEvent.setup()
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))
    await screen.findByRole('radiogroup', { name: 'Environment' })

    await chooseEnvironment(user, 'staging')

    openAdvanced()
    fireEvent.click(triggerById('promote-target-app'))
    const options = selectOptionTexts()
    expect(options).toContain('web-staging')
    expect(options).not.toContain('web-prod')
    expect(options).not.toContain('other-staging')
    // The app being promoted never lists itself as a target.
    expect(options).not.toContain('web')
  })

  it('sends no target param when auto-detect stays selected', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute(apps),
      'GET /api/v1/apps/web/promote/preview': jsonRoute(
        fakePreview('web-staging'),
      ),
    })
    const user = userEvent.setup()
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))
    await screen.findByRole('radiogroup', { name: 'Environment' })

    await chooseEnvironment(user, 'staging')

    await waitFor(() => {
      const url = findPreviewCallUrl(fetchMock)
      expect(url).toBeTruthy()
      expect(url).not.toContain('target=')
    })
  })

  it('sends the picked app as the target param once selected', async () => {
    const fetchMock = mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute(apps),
      'GET /api/v1/apps/web/promote/preview': jsonRoute(
        fakePreview('web-staging'),
      ),
    })
    const user = userEvent.setup()
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))
    await screen.findByRole('radiogroup', { name: 'Environment' })

    await chooseEnvironment(user, 'staging')
    openAdvanced()
    await pickOption(user, 'promote-target-app', 'web-staging')

    await waitFor(() => {
      expect(triggerById('promote-target-app')).toHaveTextContent('web-staging')
    })
    await waitFor(() => {
      const url = findPreviewCallUrl(fetchMock)
      expect(url).toBeTruthy()
      expect(url).toContain('target=web-staging')
    })
  })

  it('shows a hint instead of an empty picker when no sibling app is tagged with the environment yet', async () => {
    mockFetchRoutes({
      'GET /api/v1/projects/proj1/environments': jsonRoute(environments),
      'GET /api/v1/apps': jsonRoute([
        fakeApp({
          name: 'web',
          project_id: 'proj1',
          environment_id: 'env-dev',
        }),
      ]),
      'GET /api/v1/apps/web/promote/preview': jsonRoute(fakePreview('web')),
    })
    const user = userEvent.setup()
    renderDialog()
    fireEvent.click(screen.getByText('Promote to...'))
    await screen.findByRole('radiogroup', { name: 'Environment' })

    await chooseEnvironment(user, 'staging')
    openAdvanced()

    expect(
      await screen.findByText(/No other apps in this project are tagged/),
    ).toBeInTheDocument()
  })
})
