import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { RetryUpgradeAction } from './RetryUpgradeAction'

const act = vi.fn()
const retryable = vi.fn(() => true)
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({ history: { push: vi.fn() } }),
}))
vi.mock('@/queries/selfUpgrade', () => ({
  selfUpgradeAttemptsQueryOptions: () => ({
    queryKey: ['attempts'],
    queryFn: () =>
      Promise.resolve([{ id: 'a1', failure: { retryable: retryable() } }]),
  }),
  useAttemptAction: () => ({
    mutate: act,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
  useStartingUpgrade: () => null,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

const view = (params: Record<string, string>) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RetryUpgradeAction
          item={{} as AttentionItem}
          feed={{ params, link: '/u' } as unknown as AttentionFeedItem}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RetryUpgradeAction', () => {
  it('retries after the confirm, with no skip or confirm flag', async () => {
    view({ attempt: 'a1', target: '2.0.0' })
    await userEvent.click(
      await screen.findByRole('button', { name: 'Retry the upgrade to 2.0.0' }),
    )
    expect(act).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(act).toHaveBeenCalledWith(
      { id: 'a1', action: 'retry' },
      expect.anything(),
    )
  })

  it('offers nothing for a rollback row or a final failure', async () => {
    retryable.mockReturnValue(false)
    view({ history: 'h1' })
    view({ attempt: 'a1' })
    await new Promise((r) => setTimeout(r, 0))
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
