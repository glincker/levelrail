import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import LanDnsCard from './LanDnsCard'

vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const status = {
  connected: true,
  kind: 'pihole',
  url: 'http://192.168.1.2',
  zone: 'home.arpa',
  records: [{ name: 'old.home.arpa', type: 'A', value: '192.168.1.10' }],
}
const plan = {
  add: [],
  remove: status.records,
  conflicts: [
    { name: 'nas.home.arpa', want: '192.168.1.10', have: ['A 192.168.1.9'] },
  ],
  present: [],
  skipped: [],
  new_zones: ['web.home.arpa'],
  pending: [{ name: 'web.home.arpa', app: 'web' }],
  hash: 'h1',
}
const reply = (body: unknown, code = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status: code }))
const fetchMock = vi.fn<typeof fetch>()
const bodies = () =>
  fetchMock.mock.calls
    .filter(([, init]) => init?.method === 'POST')
    .map(([, init]) => JSON.parse(init?.body as string) as unknown)

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <LanDnsCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )

beforeEach(async () => {
  await i18n.loadNamespaces('lanDns')
  vi.stubGlobal('fetch', fetchMock.mockReset())
})
afterEach(() => vi.unstubAllGlobals())

it('shows old values, then confirms that exact plan and reports this run', async () => {
  fetchMock.mockImplementation((_, init) => {
    if (init?.method !== 'POST') return reply(status)
    if (bodies().length === 1) return reply({ dry_run: true, plan })
    return reply({
      dry_run: false,
      plan,
      run: {
        at: '2026-01-01T00:00:00Z',
        added: [],
        removed: [],
        conflicts: [],
        skipped: [],
        pending: [],
        error: 'server stopped answering',
      },
    })
  })
  view()
  fireEvent.click(await screen.findByText('Check now'))
  expect(await screen.findByText(/A 192\.168\.1\.9/)).toBeTruthy()
  expect(screen.getByText('web.home.arpa')).toBeTruthy()
  expect(screen.getByText('web.home.arpa (web)')).toBeTruthy()
  fireEvent.click(screen.getByText('Apply'))
  expect(await screen.findByText('server stopped answering')).toBeTruthy()
  expect(screen.queryByText('Done')).toBeNull()
  expect(bodies()).toEqual([
    { confirm: false },
    { confirm: true, plan_hash: 'h1' },
  ])
})

it('offers to allow a private address when the server refuses it', async () => {
  fetchMock.mockImplementation((_, init) =>
    init?.method === 'POST'
      ? reply({ error: 'blocked', code: 'private_network_blocked' }, 422)
      : reply(status),
  )
  view()
  fireEvent.click(await screen.findByText('Check now'))
  expect(
    await screen.findByText('Allow private addresses and try again'),
  ).toBeTruthy()
  fireEvent.click(screen.getByText('Disconnect'))
  expect(
    await screen.findByText('Forget the server without cleaning up'),
  ).toBeTruthy()
})

it('offers to forget the server when a disconnect stops halfway', async () => {
  fetchMock.mockImplementation((_, init) => {
    if (init?.method !== 'POST') return reply(status)
    if (bodies().length === 1) return reply({ dry_run: true, plan })
    const run = { added: [], removed: [], conflicts: [], skipped: [] }
    return reply({
      dry_run: false,
      plan,
      run: { ...run, pending: [], error: 'refused' },
    })
  })
  view()
  fireEvent.click(await screen.findByText('Disconnect'))
  fireEvent.click(await screen.findByText('Remove the names and disconnect'))
  fireEvent.click(
    await screen.findByText('Forget the server without cleaning up'),
  )
  await vi.waitFor(() =>
    expect(bodies().at(-1)).toEqual({ force: true, confirm: false }),
  )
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
