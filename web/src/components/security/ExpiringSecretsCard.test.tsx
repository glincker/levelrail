import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { ExpiringSecretsCard } from './ExpiringSecretsCard'
import { AllI18n } from '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('./ReplaceExpiringSecretDialog', () => ({
  default: ({ appName, secretKey }: { appName: string; secretKey: string }) => (
    <p>{`dialog ${appName} ${secretKey}`}</p>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('opens the replace dialog for the clicked row', async () => {
  vi.stubGlobal('fetch', () =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          warn_days: 14,
          items: [
            {
              app: 'api',
              key: 'PAY_KEY',
              expires_at: '2027-01-01T00:00:00Z',
              days_left: 5,
              expired: false,
            },
          ],
        }),
      ),
    ),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <ExpiringSecretsCard isRoot />
      </QueryClientProvider>
    </AllI18n>,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Replace PAY_KEY of api' }),
  )
  expect(await screen.findByText('dialog api PAY_KEY')).toBeInTheDocument()
})
