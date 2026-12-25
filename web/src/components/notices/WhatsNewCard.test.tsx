import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { Wrap } from '../onboarding/onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
const toasts = vi.hoisted(() => vi.fn())
vi.mock('@/components/ui/toast', () => ({ toast: { add: toasts } }))

import { WhatsNewCard } from './WhatsNewCard'

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))
const at = (card: string, state = 'not_started') => ({
  state,
  current_step: 'welcome',
  flow_version: 1,
  enabled: true,
  card,
})
const TITLE = "See what's new and finish your setup"

afterEach(() => {
  vi.unstubAllGlobals()
  toasts.mockClear()
})

it('offers the flow and goes away for good once dismissed', async () => {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    reply(init?.method === 'PUT' ? at('', 'dismissed') : at('whats_new')),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(<WhatsNewCard />, { wrapper: Wrap })
  expect(await screen.findByRole('region', { name: TITLE })).toBeInTheDocument()
  expect(screen.getByRole('link')).toHaveAttribute('href', '/welcome')
  fireEvent.click(screen.getByRole('button', { name: 'Do not show again' }))
  await waitFor(() => expect(screen.queryByRole('region')).toBeNull())
  expect(fetchMock.mock.calls.at(-1)?.[1]?.body).toBe('{"state":"dismissed"}')
})

it('stays and says so when dismissing could not be saved', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      init?.method === 'PUT'
        ? reply({ error: 'offline' }, 500)
        : reply(at('whats_new')),
    ),
  )
  render(<WhatsNewCard />, { wrapper: Wrap })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Do not show again' }),
  )
  await waitFor(() => expect(toasts).toHaveBeenCalled())
  expect(screen.getByRole('region', { name: TITLE })).toBeInTheDocument()
})

it('is not shown to a new account', async () => {
  const fetchMock = vi.fn(() => reply(at('setup')))
  vi.stubGlobal('fetch', fetchMock)
  render(<WhatsNewCard />, { wrapper: Wrap })
  await waitFor(() => expect(fetchMock).toHaveBeenCalled())
  expect(screen.queryByRole('region')).toBeNull()
})
