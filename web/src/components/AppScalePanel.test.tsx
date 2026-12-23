import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { AppScalePanel } from './AppScalePanel'
import resourcesEn from '../locales/en/resources.json'
import commonEn from '../locales/en/common.json'
import nodesEn from '../locales/en/nodes.json'
import appReplicasEn from '../locales/en/appReplicas.json'
import type { AppDetail } from '../types/appDetail'

vi.mock('../queries/appsMetrics', () => ({
  useAppMetricsRow: () => ({
    data: { name: 'web', cpu_percent: 42, memory_usage_bytes: 200 * 1024 ** 2 },
  }),
}))
vi.mock('../queries/autoscale', () => ({
  autoscaleQueryOptions: () => ({
    queryKey: ['t'],
    queryFn: () => ({
      min_replicas: 1,
      max_replicas: 4,
      condition: {
        healthy: true,
        reason: 'WithinTarget',
        message: 'On target',
      },
    }),
  }),
}))
const upstreams = vi.hoisted(() => ({
  current: [] as Record<string, unknown>[],
}))
vi.mock('../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [{ id: 'n2', name: 'box-2' }] }),
}))
vi.mock('../queries/appLoadBalancer', () => ({
  useAppLoadBalancer: () => ({ data: { configured: true } }),
  useAppLoadBalancerStatus: () => ({ data: { upstreams: upstreams.current } }),
}))

function copy(replica: number, node_id?: string) {
  const healthy = replica !== 1
  const state = healthy ? 'healthy' : 'unhealthy'
  return { id: String(replica), replica, node_id, state, healthy }
}

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['resources', 'common', 'nodes', 'appReplicas'],
  defaultNS: 'common',
  resources: {
    en: {
      resources: resourcesEn,
      common: commonEn,
      nodes: nodesEn,
      appReplicas: appReplicasEn,
    },
  },
  interpolation: { escapeValue: false },
})

function renderPanel(replicas: number) {
  const app = {
    name: 'web',
    replicas,
    resources: { memory_bytes: 512 * 1024 ** 2 },
  } as AppDetail
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <AppScalePanel app={app} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('AppScalePanel', () => {
  it('names the server of each of 3 copies on 2 servers', () => {
    upstreams.current = [copy(0), copy(1, 'n2'), copy(2, 'n2')]
    renderPanel(3)
    expect(screen.getByText('512 MiB')).toBeTruthy()
    expect(screen.getByText('42.0%')).toBeTruthy()
    expect(screen.getByText('Replica 3')).toBeTruthy()
    expect(screen.getByText('Unhealthy')).toBeTruthy()
    expect(screen.getByText('This server')).toBeTruthy()
    expect(screen.getAllByText('box-2')).toHaveLength(2)
    expect(
      screen.queryByText(
        /copies run on one server|replicas run on the same server/,
      ),
    ).toBeNull()
    expect(screen.getByText(/bigger host/)).toBeTruthy()
  })

  it('warns when all copies are on one server', () => {
    upstreams.current = [copy(0, 'n2'), copy(1, 'n2')]
    renderPanel(2)
    expect(screen.getByText(/All 2 copies run on one server/)).toBeTruthy()
  })

  it('keeps the generic notice without per-copy data', () => {
    upstreams.current = []
    renderPanel(2)
    expect(screen.getByText(/same server/)).toBeTruthy()
  })
})
