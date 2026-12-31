import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import en from '../../../locales/en/statusFix.json'
import { RevokeUnusedTokenAction } from './RevokeUnusedTokenAction'

const revoke = vi.fn<(id: string) => Promise<void>>(() => Promise.resolve())
const root = vi.fn(() => true)
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root() }))
vi.mock('@/queries/tokens', () => ({
  revokeToken: (id: string) => revoke(id),
  tokenKeys: { list: () => ['tokens'] },
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))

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
        <RevokeUnusedTokenAction
          item={{} as AttentionItem}
          feed={
            {
              id: 'token_unused:ci:tok_2',
              params: { name: 'ci' },
            } as unknown as AttentionFeedItem
          }
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RevokeUnusedTokenAction', () => {
  it('names the token and revokes only that id after a confirm', async () => {
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(screen.getByText('Revoke token ci?')).toBeInTheDocument()
    expect(revoke).not.toHaveBeenCalled()
    const buttons = screen.getAllByRole('button', { name: 'Revoke' })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(revoke.mock.calls).toEqual([['tok_2']])
  })

  it('renders nothing for a user without root', () => {
    root.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
