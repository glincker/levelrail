import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import templatesEn from '../../locales/en/templates.json'
import type { ServiceTemplateDetail } from '../../queries/serviceTemplates'
import type { TemplateAccess } from '../../types/compose'
import { TemplateLoginGuide } from './TemplateLoginGuide'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['templates'],
  defaultNS: 'templates',
  resources: { en: { templates: templatesEn } },
  interpolation: { escapeValue: false },
})

const posts: string[] = []

function renderGuide(
  access: Partial<TemplateAccess>,
  gate: Record<string, unknown> | number,
) {
  posts.length = 0
  let current = gate
  vi.stubGlobal('fetch', (input: RequestInfo | URL, init?: RequestInit) => {
    const url = input instanceof Request ? input.url : input.toString()
    const json = (body: unknown, status = 200) =>
      Promise.resolve(new Response(JSON.stringify(body), { status }))
    if (init?.method === 'POST') {
      posts.push(url)
      current = { app: 'blog-web', enabled: false }
      return json(current)
    }
    if (url.endsWith('/login-gate')) {
      return typeof current === 'number'
        ? json({ error: 'forbidden' }, current)
        : json(current)
    }
    if (url.endsWith('/email')) return json({ attached: false })
    return json({}, 404)
  })
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TemplateLoginGuide
          app={{
            name: 'blog-web',
            domains: ['blog.example.com'],
            env: { ADMIN_USER: 'root' },
            secret_env: ['ADMIN_PASSWORD'],
          }}
          template={
            {
              id: 'tpl',
              access: {
                kind: 'first_visitor',
                service: 'web',
                source: 'https://example.test',
                ...access,
              },
            } as ServiceTemplateDetail
          }
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('TemplateLoginGuide', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('opens a held app only after the confirm', async () => {
    renderGuide({ path: '/setup' }, { enabled: true, setup_hold: true })
    expect(
      screen.getByRole('link', { name: templatesEn.login.openSetup }),
    ).toHaveAttribute('href', 'https://blog.example.com/setup')
    await userEvent.click(
      await screen.findByRole('button', { name: templatesEn.login.release }),
    )
    expect(posts).toEqual([])
    const dialog = await screen.findByRole('dialog')
    const confirm = Array.from(dialog.querySelectorAll('button')).find(
      (b) => b.textContent === templatesEn.login.release,
    )
    expect(confirm).toBeDefined()
    if (confirm) await userEvent.click(confirm)
    await waitFor(() => {
      expect(posts).toEqual(['/api/v1/apps/blog-web/setup-hold/release'])
    })
  })

  it('warns when a first visitor app is open', async () => {
    renderGuide({}, { enabled: false })
    expect(await screen.findByText(templatesEn.login.open)).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('does not claim a state it could not read', async () => {
    renderGuide({}, 403)
    expect(
      await screen.findByText(templatesEn.login.stateUnknown),
    ).toBeInTheDocument()
  })

  it('names the variable of a generated password', () => {
    renderGuide(
      {
        kind: 'generated',
        username_env: 'ADMIN_USER',
        password_env: 'ADMIN_PASSWORD',
      },
      { enabled: false },
    )
    expect(
      screen.getByText(/Sign in as root.*stored as ADMIN_PASSWORD/),
    ).toBeInTheDocument()
  })
})
