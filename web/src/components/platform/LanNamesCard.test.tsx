import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import LanNamesCard from './LanNamesCard'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

const base = {
  enabled: true,
  new_apps: false,
  networks: [
    { interface: 'eth0', address: '192.168.1.10', subnet: '192.168.1.0/24' },
  ],
  names: [
    {
      name: 'nas.local',
      app: 'nas',
      state: 'conflict',
      holder: '192.168.1.9',
      url: 'https://nas.local',
    },
    {
      name: 'router.local',
      app: 'web',
      state: 'pending',
      url: 'https://router.local',
    },
  ],
  candidates: [{ app: 'photos', name: 'photos.local' }],
  guarded: [{ app: 'vault', name: 'vault.local' }],
}
const reply = (body: unknown, code = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status: code }))
const fetchMock = vi.fn<typeof fetch>()
const writes = () =>
  fetchMock.mock.calls
    .filter(([, init]) => init?.method !== undefined)
    .map(([url, init]) => [
      init?.method,
      url,
      JSON.parse(init?.body as string) as unknown,
    ])

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <LanNamesCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.loadNamespaces('lanNames')
  vi.stubGlobal('fetch', fetchMock.mockReset())
})
afterEach(() => vi.unstubAllGlobals())

it('names the device in a conflict and allows a waiting name for its app', async () => {
  fetchMock.mockImplementation(() => reply(base))
  view()
  expect(await screen.findByText(/192\.168\.1\.9/)).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Allow router.local' }))
  await vi.waitFor(() =>
    expect(writes()).toEqual([
      [
        'POST',
        '/api/v1/settings/lan-names/approve',
        { names: [{ name: 'router.local', app: 'web' }] },
      ],
    ]),
  )
})

it('adds the domain to the app before it allows the name', async () => {
  fetchMock.mockImplementation(() => reply(base))
  view()
  fireEvent.click(await screen.findByText('Add photos.local'))
  await vi.waitFor(() =>
    expect(writes()).toEqual([
      [
        'PATCH',
        '/api/v1/apps/photos/domains',
        { add: ['photos.local'], dns: 'off' },
      ],
      [
        'POST',
        '/api/v1/settings/lan-names/approve',
        { names: [{ name: 'photos.local', app: 'photos' }] },
      ],
    ]),
  )
})

it('adds all apps but the ones with an access rule, and says why', async () => {
  fetchMock.mockImplementation(() =>
    reply({
      ...base,
      candidates: [...base.candidates, { app: 'music', name: 'music.local' }],
    }),
  )
  view()
  expect(await screen.findByText('vault')).toBeTruthy()
  expect(screen.getByText(/would go around it/)).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Add all (2)' }))
  await vi.waitFor(() => expect(writes()).toHaveLength(4))
  expect(JSON.stringify(writes())).not.toContain('vault')
})

it('allows nothing when the domain could not be added', async () => {
  fetchMock.mockImplementation((_, init) =>
    init?.method === 'PATCH'
      ? reply({ error: 'domain is taken' }, 409)
      : reply(base),
  )
  view()
  fireEvent.click(await screen.findByText('Add photos.local'))
  expect(await screen.findByText('domain is taken')).toBeTruthy()
  expect(writes()).toHaveLength(1)
})

it('shows only the switch while off, also when lists are null', async () => {
  fetchMock.mockImplementation(() =>
    reply({
      enabled: false,
      new_apps: false,
      networks: null,
      names: null,
      candidates: null,
      guarded: null,
    }),
  )
  view()
  const toggle = await screen.findByRole('switch')
  fireEvent.click(toggle)
  await vi.waitFor(() =>
    expect(writes()).toEqual([
      ['PATCH', '/api/v1/settings/lan-names', { enabled: true }],
    ]),
  )
})
