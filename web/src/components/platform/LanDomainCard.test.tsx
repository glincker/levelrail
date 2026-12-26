import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { LanDomainCard } from './LanDomainCard'

const isRoot = vi.fn(() => true)
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => isRoot() }))

const status = {
  domain: '',
  enabled: false,
  address: '192.168.1.10',
  address_auto: true,
  wildcard_record: false,
  certificate: 'not_applicable',
  next_actions: [],
}
const record = { type: 'A', name: '*.home', value: '192.168.1.10' }
const conflict = {
  dry_run: true,
  enabled: false,
  domain: 'home.example.com',
  address: '192.168.1.10',
  dns: {
    domain: '*.home.example.com',
    dns: 'preview',
    planned: 'conflict',
    record,
    replaced: [{ type: 'A', name: '*.home', value: '192.168.1.9' }],
    message: 'a different record exists; it would not be overwritten',
  },
}
const reply = (body: unknown) =>
  Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
const fetchMock = vi.fn<typeof fetch>()
const bodies = () =>
  fetchMock.mock.calls
    .filter(([, init]) => init?.method === 'POST')
    .map(([, init]) => JSON.parse(init?.body as string) as unknown)

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <LanDomainCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.loadNamespaces('lanDomain')
  isRoot.mockReturnValue(true)
  vi.stubGlobal('fetch', fetchMock.mockReset())
  fetchMock.mockImplementation((_, init) =>
    reply(init?.method === 'POST' ? conflict : status),
  )
})
afterEach(() => vi.unstubAllGlobals())

it('previews first and shows the old record before replacing it', async () => {
  view()
  fireEvent.change(await screen.findByLabelText('LAN domain'), {
    target: { value: 'home.example.com' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Preview record' }))
  expect(await screen.findByText(/192\.168\.1\.9$/)).toBeTruthy()
  expect(screen.getByText(conflict.dns.message)).toBeTruthy()
  expect(bodies()).toEqual([
    {
      domain: 'home.example.com',
      address: '',
      confirm: false,
      replace: false,
    },
  ])
  fireEvent.click(
    screen.getByRole('button', { name: 'Replace the existing record' }),
  )
  await vi.waitFor(() => {
    expect(bodies()[1]).toMatchObject({ confirm: true, replace: true })
  })
})

it('is read only without the root ability', async () => {
  isRoot.mockReturnValue(false)
  view()
  expect(
    await screen.findByText(
      'Only an account with the root ability can change the LAN domain.',
    ),
  ).toBeTruthy()
  expect(
    await screen.findByRole('button', { name: 'Preview record' }),
  ).toHaveProperty('disabled', true)
})

it('offers a retry when the status fails to load', async () => {
  fetchMock.mockImplementation(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status: 403 }),
    ),
  )
  view()
  const retry = await screen.findByRole(
    'button',
    { name: 'Retry' },
    { timeout: 4000 },
  )
  const before = fetchMock.mock.calls.length
  fireEvent.click(retry)
  await vi.waitFor(() =>
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
  )
})
