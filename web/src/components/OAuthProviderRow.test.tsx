import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import en from '../locales/en/settings.json'
import { OAuthProviderRow } from './OAuthProviderRow'

vi.mock('../lib/serverAddress', () => ({
  useServerBase: () => ({ base: 'https://hub.example.com' }),
}))

function renderRow(configured: boolean) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <OAuthProviderRow
          settings={{
            provider: 'github',
            enabled: configured,
            client_id: configured ? 'abc' : undefined,
            has_client_secret: configured,
          }}
        />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('OAuthProviderRow', () => {
  it('shows the callback URL and next step', () => {
    renderRow(true)
    expect(
      screen.getByText(
        'https://hub.example.com/api/v1/auth/oauth/github/callback',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getAllByText('People can sign in with GitHub.').length,
    ).toBeGreaterThan(0)
  })

  it('opens setup in a modal without showing a stored secret', () => {
    renderRow(true)
    fireEvent.click(
      screen.getByRole('button', {
        name: `${en.oauthPage.configure} GitHub`,
      }),
    )
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByLabelText(en.oauthPage.clientSecret.label)).toHaveValue(
      '',
    )
  })

  it('offers setup for a provider with no credentials', () => {
    renderRow(false)
    expect(
      screen.getByRole('button', { name: `${en.oauthPage.setUp} GitHub` }),
    ).toBeInTheDocument()
  })
})
