import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { ClusterDetail } from './ClusterDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'clusters'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

function wrap(node: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
    </QueryClientProvider>,
  )
}

function json(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ClusterDetail health', () => {
  it('shows version, nodes ready and ratio', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/health')) {
          return Promise.resolve(
            json({
              server_version: 'v1.31.2',
              node_count: 3,
              nodes_ready: 2,
              ready_ratio: 0.667,
              healthy: false,
            }),
          )
        }
        return Promise.resolve(
          json({ nodes: [], namespaces: [], workloads: [], truncated: false }),
        )
      }),
    )
    wrap(<ClusterDetail name="lab" />)
    expect(await screen.findByText('v1.31.2')).toBeInTheDocument()
    expect(screen.getByText('2 of 3 nodes ready')).toBeInTheDocument()
    expect(screen.getByText('67% ready')).toBeInTheDocument()
    expect(screen.getByText('Degraded')).toBeInTheDocument()
  })
})
