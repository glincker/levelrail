import { Suspense, useState, type ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import accountEn from '../../locales/en/account.json'
import commonEn from '../../locales/en/common.json'
import connectSetupEn from '../../locales/en/connectSetup.json'
import getStartedEn from '../../locales/en/getStarted.json'
import onboardingEn from '../../locales/en/onboarding.json'
import settingsEn from '../../locales/en/settings.json'
import settingsEmailEn from '../../locales/en/settingsEmail.json'
import signInEn from '../../locales/en/signIn.json'
import uiSharedEn from '../../locales/en/uiShared.json'
import updatesEn from '../../locales/en/updates.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: [
    'common',
    'onboarding',
    'account',
    'settings',
    'settingsEmail',
    'updates',
    'signIn',
    'uiShared',
    'getStarted',
    'connectSetup',
  ],
  defaultNS: 'common',
  resources: {
    en: {
      common: commonEn,
      connectSetup: connectSetupEn,
      getStarted: getStartedEn,
      onboarding: onboardingEn,
      account: accountEn,
      settings: settingsEn,
      settingsEmail: settingsEmailEn,
      updates: updatesEn,
      signIn: signInEn,
      uiShared: uiSharedEn,
    },
  },
  interpolation: { escapeValue: false },
})

/** Wrap gives a test a fresh query client and the English strings the onboarding steps read. */
export function Wrap({ children }: { children: ReactNode }) {
  const [qc] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  )
  return (
    <QueryClientProvider client={qc}>
      {/* Without a boundary here a suspended step would restart with a new client forever. */}
      <I18nextProvider i18n={i18n}>
        <Suspense fallback={null}>{children}</Suspense>
      </I18nextProvider>
    </QueryClientProvider>
  )
}
