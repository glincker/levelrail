import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { DrainStoppedAction } from './DrainStoppedAction'

const uncordon = vi.fn()
const can = vi.fn(() => true)
const error = vi.fn((): Error | null => null)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => can() }),
}))
vi.mock('@/queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [{ id: 'n1', is_local: false }] }),
  useUncordonNode: () => ({
    mutate: uncordon,
    reset: vi.fn(),
    error: error(),
    isPending: false,
  }),
}))
vi.mock('@/components/DrainNodeDialog', () => ({
  DrainNodeDialog: () => <p>drain dialog</p>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

const feed = {
  subject: 'n1',
  params: { name: 'edge' },
} as unknown as AttentionFeedItem
const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <DrainStoppedAction item={{} as AttentionItem} feed={feed} />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('DrainStoppedAction', () => {
  it('uncordons once, after the confirm', async () => {
    view()
    await userEvent.click(screen.getByRole('button', { name: 'Uncordon edge' }))
    expect(uncordon).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Uncordon' }))
    expect(uncordon).toHaveBeenCalledTimes(1)
    expect(uncordon).toHaveBeenCalledWith('n1', expect.anything())
  })

  it('shows the server error and reuses the drain dialog', async () => {
    error.mockReturnValue(new Error('node is offline'))
    view()
    await userEvent.click(
      screen.getByRole('button', { name: 'Drain edge again' }),
    )
    expect(screen.getByText('drain dialog')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Uncordon edge' }))
    expect(screen.getByText('node is offline')).toBeInTheDocument()
  })

  it('is hidden without the ability', () => {
    can.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
