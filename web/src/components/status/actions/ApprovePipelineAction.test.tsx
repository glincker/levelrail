import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import en from '../../../locales/en/statusFix.json'
import { ApprovePipelineAction } from './ApprovePipelineAction'

const can = vi.fn(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => can() }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))

const mutate = vi.fn()
vi.mock('@/queries/pipelines', () => ({
  useDecidePipelineApproval: () => ({
    mutate,
    reset: vi.fn(),
    isPending: false,
    isSuccess: false,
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
        <ApprovePipelineAction
          item={{} as AttentionItem}
          feed={
            {
              params: { name: 'web', run: 'r1', approval: '7' },
            } as unknown as AttentionFeedItem
          }
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('ApprovePipelineAction', () => {
  it.each([
    ['Approve', 'approved'],
    ['Reject', 'rejected'],
  ])('%s decides that gate only after a confirm', async (word, decision) => {
    mutate.mockClear()
    view()
    await userEvent.click(
      screen.getByRole('button', { name: new RegExp(`^${word}`) }),
    )
    expect(mutate).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: word }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ approvalId: 7, decision })
  })

  it('renders nothing without the ability', () => {
    can.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
