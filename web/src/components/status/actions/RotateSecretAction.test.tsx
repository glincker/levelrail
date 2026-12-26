import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/secretRotation.json'
import { RotateSecretAction } from './RotateSecretAction'

const rotate = vi.fn()
const auto = vi.fn(() => true)
const state = vi.fn(() => 'idle')
vi.mock('@/hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))
vi.mock('@/queries/secretRotation', () => ({
  useAppRotationPolicies: () => ({
    data: [{ key: 'TOKEN', auto_rotate: auto(), state: state() }],
  }),
  useRotateNow: () => ({
    mutate: rotate,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { secretRotation: en } },
  initAsync: false,
})

const feed = { params: { app: 'web', key: 'TOKEN' } } as unknown
const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RotateSecretAction
          item={{} as AttentionItem}
          feed={feed as AttentionFeedItem}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('RotateSecretAction', () => {
  it('rotates only after the confirm', async () => {
    view()
    await userEvent.click(screen.getByRole('button', { name: 'Rotate now' }))
    expect(rotate).not.toHaveBeenCalled()
    const buttons = screen.getAllByRole('button', { name: 'Rotate now' })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(rotate).toHaveBeenCalledWith('TOKEN', expect.anything())
  })

  it('says a retry only restarts', async () => {
    state.mockReturnValue('restart_failed')
    view()
    await userEvent.click(screen.getByRole('button', { name: 'Retry restart' }))
    expect(screen.getByText(/none is generated/)).toBeInTheDocument()
    expect(screen.queryByText(/new value is generated/)).not.toBeInTheDocument()
  })

  it('offers nothing for a manual secret', () => {
    auto.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
