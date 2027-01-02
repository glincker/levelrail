import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import en from '../../../locales/en/statusFix.json'
import { RetryMailAction } from './RetryMailAction'

const can = vi.fn(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => can() }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))

const retry = vi.fn<
  (
    ...args: [string, string, number[] | undefined, boolean]
  ) => Promise<{ changed: number }>
>(() => Promise.resolve({ changed: 2 }))
vi.mock('@/queries/mailDelivery', () => ({
  useMailDelivery: () => ({ data: { can_act: true } }),
  retryMailCause: (...args: [string, string, number[] | undefined, boolean]) =>
    retry(...args),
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
        <RetryMailAction
          item={{} as AttentionItem}
          feed={
            {
              params: { name: 'mail-mox', cause: 'greylisting' },
            } as unknown as AttentionFeedItem
          }
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RetryMailAction', () => {
  it('retries the cause of the row and says how many were sent', async () => {
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(retry.mock.calls).toEqual([
      ['mail-mox', 'greylisting', undefined, false],
    ])
    expect(await screen.findByText('2 messages sent again')).toBeInTheDocument()
  })

  it('renders nothing without the ability', () => {
    can.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
