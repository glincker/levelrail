import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import en from '../../../locales/en/statusFix.json'
import { RetryFunctionQueueAction } from './RetryFunctionQueueAction'

const can = vi.fn(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => can() }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))

const mutate = vi.fn()
vi.mock('@/queries/functionQueue', () => ({
  useFunctionQueue: () => ({ data: { retryable: 3 } }),
  useFunctionQueueAction: () => ({ mutate, isPending: false }),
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
        <RetryFunctionQueueAction
          item={{} as AttentionItem}
          feed={{ params: { app: 'thumbs' } } as unknown as AttentionFeedItem}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RetryFunctionQueueAction', () => {
  it('retries the count the queue showed', async () => {
    view()
    await userEvent.click(screen.getByRole('button'))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ verb: 'retry', count: 3 })
  })

  it('renders nothing without the ability', () => {
    can.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
