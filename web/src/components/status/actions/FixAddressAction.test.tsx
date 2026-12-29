import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { FixAddressAction } from './FixAddressAction'

const findings = vi.fn(() => [{ id: 'f1', fixable: true }])
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('@/queries/appAddresses', () => ({
  useAppAddresses: () => ({ data: { findings: findings() } }),
}))
vi.mock('@/components/addresses/FixAddressDialog', () => ({
  default: ({ finding }: { finding: { id: string } }) => (
    <p>dialog {finding.id}</p>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { statusFix: en } },
  initAsync: false,
})

const feed = {
  id: 'app_address_broken:f1',
  kind: 'app_address_broken',
  subject: 'web',
} as unknown as AttentionFeedItem
const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <FixAddressAction item={{} as AttentionItem} feed={feed} />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('FixAddressAction', () => {
  it('opens the finding of the row', async () => {
    view()
    await userEvent.click(
      screen.getByRole('button', { name: 'Fix the address of web' }),
    )
    expect(screen.getByText('dialog f1')).toBeInTheDocument()
  })

  it('offers nothing when the finding is gone or has no fix', () => {
    findings.mockReturnValue([{ id: 'f1', fixable: false }])
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
