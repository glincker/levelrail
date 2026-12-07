import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import kitEn from '../../locales/en/settingsKit.json'
import uiSharedEn from '../../locales/en/uiShared.json'
import commonEn from '../../locales/en/common.json'
import safetyEn from '../../locales/en/deploySafety.json'
import { BrandContext } from '../../lib/brandContext'
import { APP_SETTINGS } from '../../lib/appSettingsIndex'
import type { AppDetail } from '../../types/appDetail'
import type { Brand } from '../../types/brand'
import { DeploySettingsIndex } from './DeploySettingsIndex'

vi.mock('./settingCards', () => ({
  WIDE_SETTINGS: new Set(),
  SETTING_CARDS: new Proxy(
    {},
    {
      get: (_target, key) => () => <p>card for {String(key)}</p>,
    },
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settingsKit', 'common', 'uiShared', 'deploySafety'],
  defaultNS: 'common',
  resources: {
    en: {
      settingsKit: kitEn,
      common: commonEn,
      uiShared: uiSharedEn,
      deploySafety: safetyEn,
    },
  },
  interpolation: { escapeValue: false },
})

const app = {
  name: 'web',
  port: 3000,
  strategy: 'rolling',
  replicas: 2,
} as AppDetail

const brand = { Name: 'Testplatform', BinaryName: 'testplatform' } as Brand

function stubApi() {
  const calls: { url: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') {
        calls.push({ url, body: JSON.parse(init.body as string) })
      }
      const body = url.endsWith('/auto-rollback') ? { enabled: false } : null
      return Promise.resolve(
        new Response(JSON.stringify(body ?? {}), {
          status: body || init?.method === 'PUT' ? 200 : 404,
        }),
      )
    }),
  )
  return calls
}

function renderPage(url = '/apps/web/deploy-settings') {
  const root = createRootRoute()
  const route = createRoute({
    getParentRoute: () => root,
    path: '/apps/$name/deploy-settings',
    validateSearch: (s: Record<string, unknown>): { panel?: string } =>
      typeof s.panel === 'string' ? { panel: s.panel } : {},
    component: () => <DeploySettingsIndex app={app} />,
  })
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: [url] }),
  })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={i18n}>
        <BrandContext.Provider value={brand}>
          <RouterProvider router={router as never} />
        </BrandContext.Provider>
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return router
}

const rows = () =>
  APP_SETTINGS.map((e) => document.getElementById(`setting-row-${e.id}`))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('deploy settings index', () => {
  it('renders a row for every setting with app values filled in', async () => {
    stubApi()
    renderPage()
    await screen.findByRole('navigation', { name: 'Deploy pipeline' })
    expect(rows().filter(Boolean)).toHaveLength(APP_SETTINGS.length)
    expect(screen.getByText('Port 3000', { selector: '[data-tone]' }))
    expect(screen.getByText('Rolling x2'))
  })

  it.each(['buildHooks', 'ciTemplates'])(
    'opens the %s card from its deep link',
    async (id) => {
      stubApi()
      renderPage(`/apps/web/deploy-settings?panel=${id}`)
      expect(await screen.findByText(`card for ${id}`)).toBeInTheDocument()
    },
  )

  it('opens a card from its row', async () => {
    stubApi()
    const user = userEvent.setup()
    const router = renderPage()
    await screen.findByRole('navigation', { name: 'Deploy pipeline' })
    await user.click(document.getElementById('setting-row-canary')!)
    expect(await screen.findByText('card for canary')).toBeVisible()
    expect(router.state.location.search).toEqual({ panel: 'canary' })
  })

  it('filters the list by pipeline stage', async () => {
    stubApi()
    const user = userEvent.setup()
    renderPage()
    const nav = await screen.findByRole('navigation', {
      name: 'Deploy pipeline',
    })
    await user.click(within(nav).getByRole('button', { name: /Build/ }))
    expect(rows().filter(Boolean)).toHaveLength(
      APP_SETTINGS.filter((e) => e.stage === 'build').length,
    )
  })

  it('turns a recommended safeguard on in one click', async () => {
    const calls = stubApi()
    const user = userEvent.setup()
    renderPage()
    await user.click(
      await screen.findByRole('button', { name: 'Turn on auto rollback' }),
    )
    await waitFor(() => {
      expect(calls).toHaveLength(1)
    })
    expect(calls[0]?.url).toContain('/apps/web/auto-rollback')
    expect(calls[0]?.body).toEqual({ enabled: true })
  })
})
