import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TwoFactorRow } from './TwoFactorCard'
import settingsEn from '../../locales/en/settings.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn } },
  interpolation: { escapeValue: false },
})

vi.mock('./QrCode', () => ({ QrCode: () => null }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TwoFactorCard', () => {
  it('keeps the recovery codes up after status turns enabled and warns on close', async () => {
    let enabled = false
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        let body: unknown = { enabled, recovery_codes_remaining: 1 }
        if (url.endsWith('/setup'))
          body = { secret: 'S', provisioning_uri: 'otpauth://x' }
        if (url.endsWith('/confirm')) {
          enabled = true
          body = { recovery_codes: ['AAAA-BBBB'] }
        }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <TwoFactorRow id="two-factor" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await user.click(
      await screen.findByRole('button', { name: /enable two-factor/i }),
    )
    await user.type(
      await screen.findByLabelText(/code from your authenticator/i),
      '123456',
    )
    await user.click(screen.getByRole('button', { name: /verify and enable/i }))
    await screen.findByText(/1 recovery code remaining/i)
    expect(await screen.findByText('AAAA-BBBB')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(
      screen.getByText(/will not be shown again\. copy/i),
    ).toBeInTheDocument()
    expect(screen.getByText('AAAA-BBBB')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /i have saved/i }))
    expect(screen.queryByText('AAAA-BBBB')).not.toBeInTheDocument()
  })
})
