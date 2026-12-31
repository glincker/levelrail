import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import passkeysEn from '../locales/en/passkeys.json'
import settingsEn from '../locales/en/settings.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../queries/passkeys', () => ({
  isPasskeySupported: () => false,
  usePasskeys: () => ({ data: [] }),
  useTestPasskey: () => ({}),
}))
vi.mock('../queries/signIn', () => ({
  loginOptionsQueryOptions: () => ({
    queryKey: ['login-options'],
    queryFn: () => new Promise(() => {}),
  }),
}))
vi.mock('./passkeys/AddPasskeyDialog', () => ({ AddPasskeyDialog: () => null }))

import { PasskeysRow } from './PasskeysCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['passkeys', 'settings'],
  defaultNS: 'passkeys',
  resources: { en: { passkeys: passkeysEn, settings: settingsEn } },
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('PasskeysRow over plain HTTP', () => {
  it('says passkeys need https, not that the browser is unsupported', () => {
    vi.stubGlobal('isSecureContext', false)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <PasskeysRow id="passkeys" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(screen.getByText(passkeysEn.blocked.insecure)).toBeTruthy()
    expect(screen.queryByText(passkeysEn.errors.unsupported)).toBeNull()
  })
})
