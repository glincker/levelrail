import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import getStartedEn from '../../locales/en/getStarted.json'
import { QuickstartBubble } from './QuickstartBubble'
import { QuickstartCard } from './QuickstartCard'
import type { MeQuickstart } from '../../queries/meQuickstart'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...rest }: { children: ReactNode; to: string }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

const root = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.value }))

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

function renderCard(ui: ReactNode = <QuickstartCard />) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>{ui}</I18nextProvider>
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
  root.value = true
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

  it('shows the undo button for skipped steps without a disclosure', async () => {
    const steps = base.steps.map((st) =>
      st.id === 'first_deploy' ? { ...st, skipped: true } : st,
    )
    mockFetch(Response.json({ ...base, steps }))
    const { container } = renderCard()
    expect(
      await screen.findByRole('button', {
        name: getStartedEn.quickstart.unskip,
      }),
    ).toBeTruthy()
    expect(container.querySelector('details')).toBeNull()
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

  it('tells a non-admin who connects a source instead of offering it', async () => {
    root.value = false
    const steps = base.steps.map((st) =>
      st.id === 'connect_source' ? { ...st, done: false } : st,
    )
    mockFetch(Response.json({ ...base, steps }))
    renderCard()
    expect(
      await screen.findByText(getStartedEn.meta.adminStep),
    ).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Connect/ })).toBeNull()
  })

  it('only hides for good from the labelled action, not by closing', async () => {
    const fn = mockFetch(Response.json(base))
    renderCard(<QuickstartBubble />)
    const ring = await screen.findByRole('button', { name: /^First deploy/ })
    fireEvent.click(ring)
    fireEvent.keyDown(await screen.findByRole('dialog'), { key: 'Escape' })
    await vi.waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    expect(fn.mock.calls.some(([, i]) => i?.method === 'POST')).toBe(false)
    fireEvent.click(ring)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Hide for good' }),
    )
    await vi.waitFor(() => {
      expect(fn).toHaveBeenCalledWith(
        '/api/v1/me/quickstart/dismiss',
        expect.anything(),
      )
    })
  })

  it('leaves the dock once the required steps are done', async () => {
    mockFetch(Response.json({ ...base, done: base.total }))
    renderCard(<QuickstartBubble />)
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByRole('button')).toBeNull()
  })
})
