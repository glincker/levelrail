import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import databasesEn from '../locales/en/databases.json'
import databaseVersionsEn from '../locales/en/databaseVersions.json'
import dbPlacementEn from '../locales/en/dbPlacement.json'
import nodesEn from '../locales/en/nodes.json'
import trafficEn from '../locales/en/traffic.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: [
    'common',
    'databases',
    'traffic',
    'nodes',
    'databaseVersions',
    'dbPlacement',
  ],
  defaultNS: 'databases',
  resources: {
    en: {
      common: commonEn,
      databases: databasesEn,
      dbPlacement: dbPlacementEn,
      traffic: trafficEn,
      nodes: nodesEn,
      databaseVersions: databaseVersionsEn,
    },
  },
  interpolation: { escapeValue: false },
})

/** Renders children with the real en/databases.json catalogue. */
export function DatabasesI18n({ children }: { children: ReactNode }) {
  return <I18nextProvider i18n={testI18n}>{children}</I18nextProvider>
}
