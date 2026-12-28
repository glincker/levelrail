import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../../locales/en/statusFix.json'
import { RemoveExpiredTokensAction } from './RemoveExpiredTokensAction'

const revoke = vi.fn((id: string) =>
  id === 'old1'
    ? Promise.reject(new Error('token is busy'))
    : Promise.resolve(),
)
const root = vi.fn(() => true)
const past = '2020-01-01T00:00:00Z'
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root() }))
vi.mock('@/queries/tokens', () => ({
  revokeToken: (id: string) => revoke(id),
  tokenKeys: { list: () => ['tokens'] },
  tokenListQueryOptions: () => ({
    queryKey: ['tokens'],
    queryFn: () =>
      Promise.resolve([
        { id: 'old1', name: 'ci', expires_at: past },
        { id: 'old2', name: 'deploy', expires_at: past },
        { id: 'used', name: 'bot', expires_at: past },
        { id: 'live', name: 'ci', expires_at: '2999-01-01T00:00:00Z' },
        { id: 'gone', name: 'x', expires_at: past, revoked_at: past },
      ]),
  }),
}))
vi.mock('@/queries/attentionFeed', () => ({
  attentionFeedKeys: { all: ['attention-feed'] },
  attentionFeedQueryOptions: () => ({
    queryKey: ['attention-feed'],
    queryFn: () =>
      Promise.resolve([
        { kind: 'token_expired_in_use', params: { names: 'bot' } },
      ]),
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RemoveExpiredTokensAction />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RemoveExpiredTokensAction', () => {
  it('revokes only idle expired tokens and names a failure', async () => {
    view()
    await userEvent.click(
      screen.getByRole('button', { name: 'Remove expired' }),
    )
    expect(await screen.findByText('deploy')).toBeInTheDocument()
    expect(revoke).not.toHaveBeenCalled()
    const buttons = screen.getAllByRole('button', { name: 'Remove expired' })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(await screen.findByText(/ci \(token is busy\)/)).toBeInTheDocument()
    expect(revoke.mock.calls.map((c) => c[0])).toEqual(['old1', 'old2'])
  })

  it('is hidden for a user without root', () => {
    root.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
