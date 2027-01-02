import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import templatesEn from '../locales/en/templates.json'
import composeEn from '../locales/en/compose.json'
import { BrowseTemplatesFields } from './BrowseTemplatesFields'
import { createTestQueryClient } from '@/test/testQueryClient'

// ServiceTemplateGrid's card links each template's name/logo to
// /templates/$id (outside any dialog), the same reason ModelRow.test.tsx
// stubs Link: useLinkProps throws without a real <RouterProvider>, which
// this suite never mounts since it only exercises the grid/form, not
// navigation.
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      params,
      ...rest
    }: {
      children?: ReactNode
      to?: string
      params?: Record<string, string>
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={`${to?.replace('$id', params?.id ?? '') ?? ''}`} {...rest}>
        {children}
      </a>
    ),
  }
})

function fakeJsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response
}

const testI18n = createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { templates: templatesEn, compose: composeEn } },
  defaultNS: 'templates',
  interpolation: { escapeValue: false },
})

function renderFields() {
  const queryClient = createTestQueryClient()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={queryClient}>
        <BrowseTemplatesFields open onCreated={() => {}} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

async function nameAndDeploy() {
  const input = await screen.findByLabelText(templatesEn.wizard.name)
  expect(input).toHaveValue('n8n')
  await userEvent.clear(input)
  await userEvent.type(input, 'shop-n8n')
  const submit = screen.getByRole('button', { name: templatesEn.wizard.deploy })
  await waitFor(() => expect(submit).toBeEnabled())
  await userEvent.click(submit)
}

describe('BrowseTemplatesFields', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('shows a RAM advisory badge only for templates that declare one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<(input: RequestInfo | URL) => Promise<Response>>(() =>
        Promise.resolve(
          fakeJsonResponse([
            {
              id: 'ollama-mistral',
              name: 'Ollama: Mistral 7B',
              slogan: "Mistral's 7B instruct model.",
              category: 'AI',
              documentation_url: 'https://ollama.com/library/mistral',
              recommended_memory_bytes: 6 * 1024 * 1024 * 1024,
            },
            {
              id: 'n8n',
              name: 'n8n',
              slogan: 'Build automations.',
              category: 'Automation',
              documentation_url: 'https://docs.n8n.io',
            },
          ]),
        ),
      ),
    )

    renderFields()

    expect(
      await screen.findByText('~6.0 GiB RAM recommended'),
    ).toBeInTheDocument()
    expect((await screen.findAllByText('n8n')).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/RAM recommended/)).toHaveLength(1)
  })

  it('asks for a prefilled name before it installs, then shows access details', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        if (url.includes('/apps/shop-n8n/compose')) {
          return Promise.resolve(
            fakeJsonResponse({
              app_id: 'n8n-ab12c',
              services: [{ name: 'n8n-ab12c', secret_env: [] }],
            }),
          )
        }
        if (url.endsWith('/service-templates/n8n')) {
          return Promise.resolve(
            fakeJsonResponse({ id: 'n8n', compose: 'services: {}' }),
          )
        }
        if (url.endsWith('/service-templates')) {
          return Promise.resolve(
            fakeJsonResponse([
              {
                id: 'n8n',
                name: 'n8n',
                slogan: 'Build automations.',
                category: 'Automation',
                requires_configuration: false,
              },
            ]),
          )
        }
        return Promise.resolve(fakeJsonResponse({}, 404))
      }),
    )
    renderFields()
    await userEvent.click(
      await screen.findByRole('button', { name: templatesEn.card.deployNow }),
    )
    await nameAndDeploy()
    expect(
      await screen.findByText(templatesEn.result.noCredentials),
    ).toBeInTheDocument()
    expect(calls.filter((c) => c.startsWith('POST'))).toEqual([
      'POST /api/v1/apps/shop-n8n/compose?template=n8n&create_only=true',
    ])
  })

  it('files a one-click deploy under the chosen project', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        if (url.endsWith('/projects')) {
          return Promise.resolve(fakeJsonResponse([{ id: 'p1', name: 'Shop' }]))
        }
        if (url.includes('/apps/shop-n8n/compose')) {
          return Promise.resolve(
            fakeJsonResponse({
              app_id: 'n8n-ab12c',
              services: [{ name: 'n8n-ab12c', secret_env: [] }],
            }),
          )
        }
        if (url.endsWith('/service-templates/n8n')) {
          return Promise.resolve(
            fakeJsonResponse({ id: 'n8n', compose: 'services: {}' }),
          )
        }
        if (url.endsWith('/service-templates')) {
          return Promise.resolve(
            fakeJsonResponse([
              {
                id: 'n8n',
                name: 'n8n',
                slogan: 'Build automations.',
                category: 'Automation',
                requires_configuration: false,
              },
            ]),
          )
        }
        return Promise.resolve(fakeJsonResponse({}, 404))
      }),
    )
    renderFields()
    await userEvent.click(await screen.findByRole('combobox'))
    await userEvent.click(await screen.findByRole('option', { name: 'Shop' }))
    await userEvent.click(
      screen.getByRole('button', { name: templatesEn.card.deployNow }),
    )
    await nameAndDeploy()
    await screen.findByText(templatesEn.result.noCredentials)
    expect(calls.some((c) => c.includes('n8n-ab12c/project'))).toBe(true)
  })

  it('names the template on a configured deploy and shows its warnings', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method === 'POST') {
          posts.push(url)
          return Promise.resolve(
            fakeJsonResponse({
              app_id: 'n8n',
              services: [{ name: 'n8n-n8n', image: 'n8nio/n8n' }],
              notices: [{ level: 'warning', message: 'n8n-n8n is open' }],
            }),
          )
        }
        if (url.endsWith('/apps/n8n/compose')) {
          return Promise.resolve(fakeJsonResponse({}, 404))
        }
        if (url.endsWith('/service-templates/n8n')) {
          return Promise.resolve(
            fakeJsonResponse({
              id: 'n8n',
              name: 'n8n',
              slogan: 'Build automations.',
              category: 'Automation',
              compose: 'services:\n  n8n:\n    image: n8nio/n8n\n',
              requirements: {
                level: 'standard',
                capabilities: [],
                findings: [],
                protections: [],
              },
            }),
          )
        }
        return Promise.resolve(fakeJsonResponse([]))
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <BrowseTemplatesFields
            open
            onCreated={() => {}}
            initialTemplateId="n8n"
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: templatesEn.wizard.deploy }),
    )
    expect(await screen.findByText('n8n-n8n is open')).toBeInTheDocument()
    expect(posts).toEqual([
      '/api/v1/apps/n8n/compose?template=n8n&create_only=true',
    ])
  })

  it('blocks a deploy over a name that is already taken', async () => {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (init?.method === 'POST') writes.push(url)
        if (url.endsWith('/apps/n8n/compose')) {
          return Promise.resolve(
            fakeJsonResponse({
              app_id: 'n8n',
              services: [{ name: 'n8n-n8n' }],
            }),
          )
        }
        if (url.endsWith('/service-templates/n8n')) {
          return Promise.resolve(
            fakeJsonResponse({
              id: 'n8n',
              name: 'n8n',
              slogan: 'Build automations.',
              category: 'Automation',
              compose: 'services:\n  n8n:\n    image: n8nio/n8n\n',
              requirements: {
                level: 'standard',
                capabilities: [],
                findings: [],
                protections: [],
              },
            }),
          )
        }
        return Promise.resolve(fakeJsonResponse({}, 404))
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <BrowseTemplatesFields
            open
            onCreated={() => {}}
            initialTemplateId="n8n"
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByText(/n8n already exists with 1 service/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: templatesEn.wizard.deploy }),
    ).toBeDisabled()
    expect(writes).toEqual([])
  })
})
