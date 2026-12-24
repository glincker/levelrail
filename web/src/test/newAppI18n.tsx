import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import appRowsEn from '../locales/en/appRows.json'
import newAppEn from '../locales/en/newApp.json'
import newAppNoGitEn from '../locales/en/newAppNoGit.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['newApp', 'newAppNoGit', 'appRows'],
  defaultNS: 'newApp',
  resources: {
    en: { newApp: newAppEn, newAppNoGit: newAppNoGitEn, appRows: appRowsEn },
  },
  interpolation: { escapeValue: false },
})

/** Renders children with the real en/newApp.json catalogue. */
export function NewAppI18n({ children }: { children: ReactNode }) {
  return <I18nextProvider i18n={testI18n}>{children}</I18nextProvider>
}
