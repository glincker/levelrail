import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { RebuildIndexesAction } from './RebuildIndexesAction'

const canRebuild = vi.fn(() => true)
vi.mock('@/queries/databaseCollation', () => ({
  useCollationCheck: (name: string) => ({
    data: { database: name, can_rebuild: canRebuild(), may_act: true },
    refetch: vi.fn(),
  }),
}))
vi.mock('@/components/databaseCollation/CollationRebuildDialog', () => ({
  CollationRebuildDialog: ({ check }: { check: { database: string } }) => (
    <p>plan for {check.database}</p>
  ),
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
        <RebuildIndexesAction
          item={{} as AttentionItem}
          feed={{ subject: 'orders' } as unknown as AttentionFeedItem}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RebuildIndexesAction', () => {
  it('opens the plan of the database on the row', async () => {
    view()
    await userEvent.click(
      screen.getByRole('button', { name: 'Rebuild the indexes of orders' }),
    )
    expect(screen.getByText('plan for orders')).toBeInTheDocument()
  })

  it('is hidden when the server cannot rebuild', () => {
    canRebuild.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
