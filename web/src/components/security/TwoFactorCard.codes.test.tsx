import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TwoFactorRow } from './TwoFactorCard'
import settingsEn from '../../locales/en/settings.json'
import recoveryEn from '../../locales/en/accountRecovery.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settings', 'accountRecovery'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, accountRecovery: recoveryEn } },
  interpolation: { escapeValue: false },
})

vi.mock('./QrCode', () => ({ QrCode: () => null }))

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderWith(remaining: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            enabled: true,
            recovery_codes_remaining: remaining,
          }),
        ),
      ),
    ),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TwoFactorRow id="two-factor" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const HINT = 'Generate new recovery codes before you run out.'

describe('recovery codes left', () => {
  it('asks for new codes when few are left', async () => {
    renderWith(3)
    expect(await screen.findByText(HINT)).toBeInTheDocument()
  })

  it('stays quiet with enough codes', async () => {
    renderWith(4)
    await screen.findByText(/4 recovery codes left/)
    expect(screen.queryByText(HINT)).not.toBeInTheDocument()
  })
})
