import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TemplateDeployForm } from './TemplateDeployForm'
import templatesEn from '../../locales/en/templates.json'
import liftInstallEn from '../../locales/en/liftInstall.json'
import type { TemplateManifest } from '../../types/compose'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  useNavigate: () => navigate,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['templates'],
  defaultNS: 'templates',
  resources: { en: { templates: templatesEn, liftInstall: liftInstallEn } },
  interpolation: { escapeValue: false },
})

const manifest: TemplateManifest = {
  id: 'wikijs',
  name: 'Wiki.js',
  description: 'A wiki.',
  category: 'Productivity',
  documentation_url: 'https://example.com',
  env: [
    { key: 'DB_PASSWORD', label: 'Database password', generate: 'password' },
    { key: 'ADMIN_EMAIL', label: 'Admin email', required: true },
    { key: 'SITE_TITLE', label: 'Site title', default: 'My wiki' },
  ],
  domains: [{ service: 'wiki', port: 3000 }],
}

function wrap(template: TemplateManifest = manifest) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <TemplateDeployForm manifest={template} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

type FetchCall = [string, RequestInit]

function installCalls(fn: { mock: { calls: unknown[][] } }): FetchCall[] {
  return (fn.mock.calls as unknown as FetchCall[]).filter(([u]) =>
    u.includes('/install'),
  )
}

const installResult = {
  app_id: 'wiki',
  services: [{ name: 'wiki-app' }],
  revision: 1,
}

function responseFor(url: string, requiresGpu: boolean): unknown {
  if (url === '/api/v1/projects') return []
  if (url === '/api/v1/gpus') {
    return [
      {
        node_id: 'n1',
        name: 'gpubox',
        present: true,
        gpu_count: 1,
        is_local: false,
        schedulable: true,
      },
    ]
  }
  if (url === '/api/v1/service-templates/wikijs') {
    return { requires_gpu: requiresGpu, requirements: { findings: [] } }
  }
  return installResult
}

function stubFetch(requiresGpu = false) {
  // The form also lists projects for its optional picker, so route by URL.
  const fn = vi.fn((url: string) =>
    Promise.resolve(
      new Response(JSON.stringify(responseFor(url, requiresGpu)), {
        status: 200,
      }),
    ),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => {
  vi.unstubAllGlobals()
  navigate.mockClear()
})

describe('TemplateDeployForm states', () => {
  it('warns about a GPU template and offers a GPU server', async () => {
    stubFetch(true)
    wrap()
    expect(
      await screen.findByRole('button', { name: 'Use gpubox' }),
    ).toBeInTheDocument()
  })

  it('shows required first, generated with controls, optional collapsed', () => {
    wrap()
    expect(screen.getByLabelText(/Admin email/)).toBeInTheDocument()
    expect(screen.getByText('Generated for you')).toBeInTheDocument()
    expect(screen.getByLabelText(/Database password/)).toHaveAttribute(
      'type',
      'password',
    )
    expect(screen.getByRole('button', { name: 'Regenerate' })).toBeVisible()
    const toggle = screen.getByRole('button', { name: /Optional settings/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByLabelText('Site title')).not.toBeVisible()
    expect(screen.getAllByRole('button', { name: 'Deploy' })).toHaveLength(1)
  })

  it('shows the default as a placeholder once optional settings open', async () => {
    wrap()
    await userEvent.click(
      screen.getByRole('button', { name: /Optional settings/ }),
    )
    expect(screen.getByLabelText('Site title')).toHaveAttribute(
      'placeholder',
      'My wiki',
    )
  })

  it('reveals a generated secret and regenerates it', async () => {
    wrap()
    const field = screen.getByLabelText(/Database password/)
    await userEvent.click(screen.getByRole('button', { name: 'Reveal' }))
    expect(field).toHaveAttribute('type', 'text')
    const first = (field as HTMLInputElement).value
    expect(first).not.toBe('')
    await userEvent.click(screen.getByRole('button', { name: 'Regenerate' }))
    expect((field as HTMLInputElement).value).not.toBe(first)
  })

  it('blocks deploy inline when a required value is missing', async () => {
    const fetchFn = stubFetch()
    wrap()
    await userEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    expect(
      await screen.findByText('Admin email is required'),
    ).toBeInTheDocument()
    expect(screen.getByLabelText(/Admin email/)).toHaveAttribute(
      'aria-invalid',
      'true',
    )
    expect(installCalls(fetchFn)).toHaveLength(0)
  })

  it('deploys with only the filled values and opens the app', async () => {
    const fetchFn = stubFetch()
    wrap()
    await userEvent.type(screen.getByLabelText(/Admin email/), 'a@b.co')
    await userEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    const calls = installCalls(fetchFn)
    expect(calls).toHaveLength(1)
    const [url, init] = calls[0] ?? ['', {}]
    expect(url).toBe('/api/v1/service-templates/wikijs/install')
    expect(JSON.parse(init.body as string)).toEqual({
      env: { ADMIN_EMAIL: 'a@b.co' },
      domains: {},
    })
  })

  it('opens optional settings and focuses a rejected file', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url === '/api/v1/projects'
            ? new Response('[]', { status: 200 })
            : new Response(
                JSON.stringify({ error: 'EXTRA_CONF exceeds the byte limit' }),
                { status: 400 },
              ),
        ),
      ),
    )
    wrap({
      ...manifest,
      env: [
        {
          key: 'EXTRA_CONF',
          label: 'Extra config',
          type: 'file',
          default: 'a=1',
        },
      ],
    })
    await userEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    const field = screen.getByLabelText('Extra config')
    await waitFor(() => expect(field).toHaveFocus())
    expect(field).toBeVisible()
    expect(field).toHaveAttribute('aria-invalid', 'true')
  })
})
