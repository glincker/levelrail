import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import getStartedEn from '../../locales/en/getStarted.json'
import { QuickstartCard } from './QuickstartCard'
import type { MeQuickstart } from '../../queries/meQuickstart'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...rest }: { children: ReactNode; to: string }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { getStarted: getStartedEn } },
  interpolation: { escapeValue: false },
})

const base: MeQuickstart = {
  steps: [
    {
      id: 'connect_source',
      done: true,
      skipped: false,
      href: '/settings/git',
      optional: false,
    },
    {
      id: 'first_deploy',
      done: false,
      skipped: false,
      href: '/apps/new',
      optional: false,
    },
  ],
  done: 1,
  total: 2,
  next_step: 'first_deploy',
  dismissed: false,
}

function renderCard() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <QuickstartCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

function mockFetch(get: Response) {
  const fn = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST'
        ? new Response(null, { status: 204 })
        : get.clone(),
    ),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('QuickstartCard', () => {
  it('hides when dismissed', async () => {
    mockFetch(Response.json({ ...base, dismissed: true }))
    const { container } = renderCard()
    await new Promise((r) => setTimeout(r, 20))
    expect(container.querySelector('section')).toBeNull()
  })

  it('hides on 403', async () => {
    mockFetch(new Response('{}', { status: 403 }))
    const { container } = renderCard()
    await new Promise((r) => setTimeout(r, 20))
    expect(container.querySelector('section')).toBeNull()
  })

  it('skip posts the step to the skip endpoint', async () => {
    const fn = mockFetch(Response.json(base))
    renderCard()
    fireEvent.click(await screen.findByRole('button', { name: 'Skip' }))
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/v1/me/quickstart/skip',
        expect.objectContaining({
          body: JSON.stringify({ step: 'first_deploy' }),
        }),
      )
    })
  })

  it('points the connect step at the Git connections page', async () => {
    const steps = base.steps.map((st) =>
      st.id === 'connect_source' ? { ...st, done: false } : st,
    )
    mockFetch(Response.json({ ...base, steps }))
    renderCard()
    const link = await screen.findByRole('link', { name: /Connect/ })
    expect(link.getAttribute('href')).toBe('/settings/git-connections')
  })
})
