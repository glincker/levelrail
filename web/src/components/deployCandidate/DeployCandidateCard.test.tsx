import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import en from '../../locales/en/deployCandidate.json'
import enDeploys from '../../locales/en/deploys.json'
import { DeployCandidateCard } from './DeployCandidateCard'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deployCandidate'],
  resources: { en: { deployCandidate: en, deploys: enDeploys } },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('opens a ready version and keeps it when making it live is refused', async () => {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST'
        ? Response.json({ error: 'settings changed' }, { status: 409 })
        : Response.json({
            app: 'web',
            available: true,
            can_build: true,
            notes: [],
            candidate: {
              id: 'cand_1',
              status: 'ready',
              url: 'https://try-1.example.com',
              ref: 'main',
              service: 'web--try-1',
              created_at: '2026-01-01T00:00:00Z',
              expires_at: '2026-01-01T04:00:00Z',
            },
          }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DeployCandidateCard appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await screen.findByText('Trying main')
  expect(document.querySelector('a')?.getAttribute('href')).toBe(
    'https://try-1.example.com',
  )
  expect(document.querySelector('time')?.getAttribute('datetime')).toBe(
    '2026-01-01T04:00:00.000Z',
  )
  fireEvent.click(screen.getByRole('button', { name: 'Make live' }))
  const dialog = await screen.findByRole('dialog')
  const confirm = [...dialog.querySelectorAll('button')].find(
    (b) => b.textContent === 'Make live',
  )
  if (!confirm) throw new Error('no confirm button')
  fireEvent.click(confirm)
  expect(await screen.findByText(/settings changed/)).toBeTruthy()
  expect(
    fetchMock.mock.calls.some(([url]) => url.endsWith('/candidate/promote')),
  ).toBe(true)
  expect(screen.getByText('Trying main')).toBeTruthy()
})

it('runs init containers in the copy only when asked', async () => {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() =>
    Promise.resolve(
      Response.json({
        app: 'web',
        available: true,
        can_build: true,
        has_init_or_sidecars: true,
        notes: [],
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DeployCandidateCard appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  const start = async () => {
    fireEvent.click(
      await screen.findByRole('button', { name: 'Try a version' }),
    )
    return screen.findByRole('dialog')
  }
  const submit = (dialog: HTMLElement) => {
    const form = dialog.querySelector('form')
    if (!form) throw new Error('no form')
    fireEvent.submit(form)
  }
  const sent = () =>
    fetchMock.mock.calls
      .filter(([, init]) => init?.method === 'POST')
      .map(([, init]) => init?.body)

  submit(await start())
  await vi.waitFor(() => {
    expect(sent()).toEqual(['{}'])
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  const dialog = await start()
  fireEvent.click(screen.getByRole('checkbox'))
  submit(dialog)
  await vi.waitFor(() => {
    expect(sent()[1]).toBe('{"with_init_and_sidecars":true}')
  })
})

it('starts a trial of the picked service only', async () => {
  const services = [
    { name: 'shop-web', service: 'web', from_git: true, active: false },
    { name: 'shop-api', service: 'api', from_git: true, active: false },
    {
      name: 'shop-jobs',
      service: 'jobs',
      from_git: true,
      active: false,
      reason: 'this app serves no HTTP port',
    },
  ]
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >((url) =>
    Promise.resolve(
      Response.json({
        app: url.split('/')[4],
        available: !url.includes('shop-jobs'),
        can_build: true,
        services,
        notes: [],
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DeployCandidateCard appName="shop-web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'jobs' }))
  expect(await screen.findByText(/serves no HTTP port/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Try a version' })).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'api' }))
  fireEvent.click(await screen.findByRole('button', { name: 'Try a version' }))
  const form = (await screen.findByRole('dialog')).querySelector('form')
  if (!form) throw new Error('no form')
  fireEvent.submit(form)
  await vi.waitFor(() => {
    const posts = fetchMock.mock.calls.filter(
      ([, init]) => init?.method === 'POST',
    )
    expect(posts.map(([url]) => url)).toEqual([
      '/api/v1/apps/shop-api/candidate',
    ])
  })
})

it('offers no image for a static site', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        Response.json({
          app: 'site',
          available: true,
          can_build: true,
          static: true,
          notes: [],
        }),
      ),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DeployCandidateCard appName="site" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Try a version' }))
  await screen.findByRole('dialog')
  expect(screen.getByLabelText('Branch, tag or commit')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Use an image' })).toBeNull()
})
