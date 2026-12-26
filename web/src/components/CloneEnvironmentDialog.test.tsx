import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CloneEnvironmentDialog } from './CloneEnvironmentDialog'
import { createTestQueryClient } from '@/test/testQueryClient'
import envDialogsEn from '../locales/en/envDialogs.json'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['envDialogs'],
  defaultNS: 'envDialogs',
  resources: { en: { envDialogs: envDialogsEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return { ...actual, useNavigate: () => vi.fn() }
})

const sourceEnv = {
  id: 'env-prod',
  project_id: 'proj1',
  name: 'prod',
  protected: false,
  created_at: '2026-01-01T00:00:00Z',
}

const preview = {
  source_environment: sourceEnv,
  new_environment_name: 'prod-staging',
  apps: [
    {
      source_app: 'web',
      suggested_new_name: 'web-staging',
      image: 'img',
      env_var_count: 1,
      secret_env_keys: [],
      current_domains: [],
      volume_count: 0,
      bind_mount_count: 0,
      has_health_check: false,
      has_database_attachment: false,
      has_host_port_pin: false,
      scheduled_task_count: 0,
    },
  ],
  environment_env_var_keys: [],
  environment_secret_env_keys: [],
  uncloned_fields: [],
  note: '',
}

// The JSON body of the first POST the mocked fetch received.
function postedBody(fetchMock: ReturnType<typeof vi.fn>): unknown {
  const calls = fetchMock.mock.calls as [unknown, RequestInit | undefined][]
  const post = calls.find(([, init]) => init?.method === 'POST')
  if (!post || typeof post[1]?.body !== 'string') return undefined
  return JSON.parse(post[1].body) as unknown
}

function json(body: unknown): Promise<Response> {
  return Promise.resolve({
    ok: true,
    status: 200,
    json: () => Promise.resolve(body),
  } as unknown as Response)
}

function stubFetch() {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : (input as Request).url
    const path = url.split('?')[0] ?? url
    if (init?.method === 'POST') {
      return json({
        environment: { ...sourceEnv, id: 'env-new', name: 'prod-staging' },
        apps: [],
        copied_secret_values: false,
        note: '',
      })
    }
    if (path.endsWith('/clone/preview')) return json(preview)
    if (path.endsWith('/environments')) return json([sourceEnv])
    return Promise.reject(new Error(`unexpected fetch: ${url}`))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('CloneEnvironmentDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('submits the prefilled name with config only and no secret values', async () => {
    const fetchMock = stubFetch()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <CloneEnvironmentDialog
          environmentId="env-prod"
          environmentName="prod"
          projectId="proj1"
        />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByText('Clone environment...'))

    expect(await screen.findByLabelText('New environment name')).toHaveValue(
      'prod-staging',
    )
    expect(
      screen.getByRole('radio', { name: /Config and env only/ }),
    ).toHaveAttribute('aria-checked', 'true')

    const submit = screen.getByRole('button', { name: 'Clone environment' })
    await waitFor(() => {
      expect(submit).toBeEnabled()
    })
    fireEvent.click(submit)

    await waitFor(() => {
      expect(postedBody(fetchMock)).toMatchObject({
        new_environment_name: 'prod-staging',
        copy_secret_values: false,
      })
    })
  })

  it('resets the form after a successful clone', async () => {
    stubFetch()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <CloneEnvironmentDialog
          environmentId="env-prod"
          environmentName="prod"
          projectId="proj1"
        />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByText('Clone environment...'))
    fireEvent.change(await screen.findByLabelText('New environment name'), {
      target: { value: 'qa' },
    })
    const submit = screen.getByRole('button', { name: 'Clone environment' })
    await waitFor(() => {
      expect(submit).toBeEnabled()
    })
    fireEvent.click(submit)
    await waitFor(() => {
      expect(screen.queryByLabelText('New environment name')).toBeNull()
    })

    fireEvent.click(screen.getByText('Clone environment...'))
    expect(await screen.findByLabelText('New environment name')).toHaveValue(
      'prod-staging',
    )
  })
})
