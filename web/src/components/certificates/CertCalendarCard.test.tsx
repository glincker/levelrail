import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertCalendarCard } from './CertCalendarCard'

vi.mock('./RuntimeNumberSettings', () => ({
  RuntimeNumberSettings: () => null,
}))

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
      <a href={to}>{children}</a>
    ),
  }
})

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

function setup() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (method === 'DELETE') return json({ error: 'revoke refused' }, 403)
      if (method === 'PUT') return json({ error: 'save refused' }, 403)
      if (url.includes('calendar/tokens')) {
        return json({
          tokens: [{ id: 't1', name: 'ops', scope: 'counts' }],
        })
      }
      if (url.includes('notification')) {
        return json([{ id: 'c1', name: 'Chat', enabled: true }])
      }
      return json({
        settings: [{ key: 'tls.calendar.alarm_days', value: ['30'] }],
      })
    }),
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <CertCalendarCard />
      </QueryClientProvider>
    </AllI18n>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('CertCalendarCard failures', () => {
  it('sends nothing until the revoke is confirmed', async () => {
    setup()
    const deletes = () =>
      vi
        .mocked(fetch)
        .mock.calls.filter(([, init]) => init?.method === 'DELETE').length
    await userEvent.click(await screen.findByRole('button', { name: /ops/ }))
    const dialog = await screen.findByRole('dialog')
    expect(deletes()).toBe(0)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Cancel' }),
    )
    expect(deletes()).toBe(0)
  })

  it('shows why a revoke failed', async () => {
    setup()
    await userEvent.click(await screen.findByRole('button', { name: /ops/ }))
    await userEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', {
        name: /ops/,
      }),
    )
    expect(await screen.findByText(/revoke refused/)).toBeInTheDocument()
  })

  it('shows why saving alarm days failed', async () => {
    setup()
    const input = await screen.findByDisplayValue('30')
    await userEvent.type(input, ', 7{Enter}')
    expect(await screen.findByText(/save refused/)).toBeInTheDocument()
  })

  it('shows why the digest switch failed', async () => {
    setup()
    await userEvent.click(await screen.findByRole('switch'))
    expect(await screen.findByText(/save refused/)).toBeInTheDocument()
  })

  it('shows why picking a digest channel failed', async () => {
    setup()
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Chat' }))
    expect(await screen.findByText(/save refused/)).toBeInTheDocument()
  })
})
