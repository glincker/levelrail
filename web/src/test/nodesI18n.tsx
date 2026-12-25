import type { ReactNode } from 'react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import nodesEn from '../locales/en/nodes.json'
import nodeRetireEn from '../locales/en/nodeRetire.json'
import nodeReserveEn from '../locales/en/nodeReserve.json'
import nodeOracleEn from '../locales/en/nodeOracle.json'
import nodeCapacityEn from '../locales/en/nodeCapacity.json'
import nodePatchEn from '../locales/en/nodePatch.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: [
    'nodes',
    'nodeRetire',
    'nodeReserve',
    'nodePatch',
    'nodeOracle',
    'nodeCapacity',
    'common',
  ],
  defaultNS: 'nodes',
  resources: {
    en: {
      nodes: nodesEn,
      nodeRetire: nodeRetireEn,
      nodeReserve: nodeReserveEn,
      nodePatch: nodePatchEn,
      nodeOracle: nodeOracleEn,
      nodeCapacity: nodeCapacityEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

/** Renders children with the real en/nodes.json catalogue. */
export function NodesI18n({ children }: { children: ReactNode }) {
  return <I18nextProvider i18n={testI18n}>{children}</I18nextProvider>
}
