import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import accountEn from '../../locales/en/account.json'
import type { LinkedAccounts, LinkSearch } from '../../queries/accountSelf'

const state = vi.hoisted(() => {
  const data: LinkedAccounts = { linked: [], available: [], proof: 'step_up' }
  return { root: false, data, start: vi.fn() }
})

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => (
    <a href="/settings/oauth">{children}</a>
  ),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => state.root }))
vi.mock('../../queries/accountSelf', () => ({
  linkedAccountsQueryOptions: () => ({
    queryKey: ['linked'],
    queryFn: () => Promise.resolve(state.data),
  }),
  useStartProviderLink: () => ({ mutate: state.start, isPending: false }),
  useUnlinkProvider: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../env/StepUpDialog', () => ({
  StepUpDialog: ({ scope }: { scope: unknown }) =>
    scope ? <div data-testid="step-up" /> : null,
}))

import { LinkedAccountsCard } from './LinkedAccountsCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { account: accountEn } },
  ns: ['account'],
  defaultNS: 'account',
})

function setup(search: LinkSearch = {}) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <LinkedAccountsCard search={search} onResultSeen={() => undefined} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  state.root = false
  state.data = { linked: [], available: [], proof: 'step_up' }
  state.start.mockReset()
})

describe('LinkedAccountsCard', () => {
  it('does not start a link from the address alone', async () => {
    state.data.available = [{ provider: 'github' }]
    state.data.proof = 'recent_sign_in'
    setup({ link: 'github' })
    expect(
      await screen.findByRole('button', { name: 'Link GitHub' }),
    ).toBeVisible()
    expect(state.start).not.toHaveBeenCalled()
    expect(screen.queryByTestId('step-up')).toBeNull()
  })

  it('asks for proof before linking when the account can give it', async () => {
    state.data.available = [{ provider: 'github' }]
    setup()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Link GitHub' }),
    )
    expect(screen.getByTestId('step-up')).toBeVisible()
    expect(state.start).not.toHaveBeenCalled()
  })

  it('still offers Unlink for a provider an admin turned off', async () => {
    state.data.linked = [
      {
        provider: 'github',
        account_label: 'dana@example.com',
        linked_at: '2026-12-03T10:00:00Z',
        provider_enabled: false,
        can_unlink: true,
      },
    ]
    setup()
    expect(await screen.findByText('Turned off by an admin')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Unlink GitHub' })).toBeEnabled()
  })

  it('sends admins to provider setup when there is none', async () => {
    state.root = true
    setup()
    expect(
      await screen.findByRole('link', { name: 'Set up providers' }),
    ).toBeVisible()
  })

  it('tells members to ask an admin', async () => {
    setup()
    expect(
      await screen.findByText('Ask an admin to turn on a sign-in provider.'),
    ).toBeVisible()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('shows why a link failed', async () => {
    setup({ link_error: 'already_linked' })
    expect(await screen.findByRole('alert')).toHaveTextContent('already linked')
  })

  it('names a SAML connection by its display name, linked or not', async () => {
    state.data.proof = 'recent_sign_in'
    state.data.linked = [
      {
        provider: 'saml:c1',
        kind: 'saml',
        display_name: 'Okta',
        linked_at: '2026-12-03T10:00:00Z',
        provider_enabled: true,
        can_unlink: true,
      },
    ]
    state.data.available = [
      { provider: 'saml:c2', kind: 'saml', display_name: 'Entra' },
    ]
    setup()
    expect(await screen.findByText('Okta')).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Link Entra' }))
    expect(state.start).toHaveBeenCalledWith('saml:c2', expect.anything())
  })

  it('blames required single sign-on, not a missing password', async () => {
    state.data.linked = [
      {
        provider: 'saml:c1',
        kind: 'saml',
        display_name: 'Okta',
        linked_at: '2026-12-03T10:00:00Z',
        provider_enabled: true,
        can_unlink: false,
        blocked_reason: 'sso_required_method',
      },
    ]
    setup()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Unlink Okta' }),
    )
    expect(screen.getByText('Single sign-on is required here')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Set a password' }),
    ).not.toBeInTheDocument()
  })
})
