import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { dashboardUrlKey } from '@/queries/dashboardUrl'
import { DashboardUrlCard } from '../DashboardUrlCard'

vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('asks before a save that stops passkeys, then resends with the confirmation', async () => {
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      const body = JSON.parse(init?.body as string) as {
        dashboard_url: string
        accept_passkey_reset?: boolean
      }
      bodies.push(body)
      return Promise.resolve(
        body.accept_passkey_reset
          ? Response.json({ dashboard_url: body.dashboard_url })
          : Response.json(
              { error: 'passkeys stop', code: 'passkeys_would_stop' },
              { status: 409 },
            ),
      )
    }),
  )
  const client = new QueryClient()
  client.setQueryData(dashboardUrlKey, { dashboard_url: 'https://old.test' })
  render(
    <QueryClientProvider client={client}>
      <DashboardUrlCard />
    </QueryClientProvider>,
  )

  fireEvent.change(screen.getByRole('textbox'), {
    target: { value: 'https://new.test' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  fireEvent.click(
    await screen.findByRole('button', { name: 'urlChange.confirm' }),
  )

  await waitFor(() => {
    expect(bodies).toEqual([
      { dashboard_url: 'https://new.test' },
      { dashboard_url: 'https://new.test', accept_passkey_reset: true },
    ])
  })
})

it('asks before saving an address the server cannot check', async () => {
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      const body = JSON.parse(init?.body as string) as {
        accept_unverified?: boolean
      }
      bodies.push(body)
      return Promise.resolve(
        body.accept_unverified
          ? Response.json({ dashboard_url: 'https://nas.local' })
          : Response.json(
              { error: 'cannot check', code: 'dashboard_url_unverified' },
              { status: 409 },
            ),
      )
    }),
  )
  const client = new QueryClient()
  client.setQueryData(dashboardUrlKey, { dashboard_url: 'https://old.test' })
  render(
    <QueryClientProvider client={client}>
      <DashboardUrlCard />
    </QueryClientProvider>,
  )
  fireEvent.change(screen.getByRole('textbox'), {
    target: { value: 'https://nas.local' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('urlUnverified.title')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'urlChange.confirm' }))
  await waitFor(() => {
    expect(bodies).toEqual([
      { dashboard_url: 'https://nas.local' },
      { dashboard_url: 'https://nas.local', accept_unverified: true },
    ])
  })
})
