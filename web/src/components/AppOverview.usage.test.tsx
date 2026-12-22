import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import appOverviewEn from '../locales/en/appOverview.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { AppDetail } from '../types/appDetail'
import { AppOverview } from './AppOverview'

const row = vi.hoisted(() => ({
  data: undefined as
    { cpu_percent?: number; memory_usage_bytes?: number } | undefined,
}))
vi.mock('../queries/appsMetrics', () => ({ useAppMetricsRow: () => row }))
vi.mock('./resourceAdvisor/AppAdvisorCard', () => ({
  AppAdvisorCard: () => null,
}))
vi.mock('./resourceAdvisor/AutoApplyRow', () => ({ AutoApplyRow: () => null }))
vi.mock('./MoveToProjectDialog', () => ({ MoveToProjectDialog: () => null }))
vi.mock('./MoveToEnvironmentDialog', () => ({
  MoveToEnvironmentDialog: () => null,
}))
vi.mock('./PlacementLabel', () => ({
  PlacementLabel: () => null,
  MoveToThisServerButton: () => null,
}))
vi.mock('./apps/GameStatusCard', () => ({ GameStatusCard: () => null }))
vi.mock('./apps/TunnelHint', () => ({ TunnelHint: () => null }))
vi.mock('./apps/VitalsCard', () => ({ VitalsCard: () => null }))
vi.mock('@/components/ui/term', () => ({ Term: () => null }))

const app = {
  name: 'web',
  image: 'web:1',
  port: 80,
  replicas: 1,
  strategy: 'recreate',
  resources: { memory_bytes: 512 * 1024 * 1024, nano_cpus: 500_000_000 },
} as AppDetail

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { appOverview: appOverviewEn } },
  interpolation: { escapeValue: false },
})

function setup() {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <AppOverview app={app} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('AppOverview live usage', () => {
  it('shows usage against the limits', async () => {
    row.data = { cpu_percent: 25, memory_usage_bytes: 128 * 1024 * 1024 }
    setup()
    expect(
      await screen.findByText('In use: 128 MiB (25% of limit)'),
    ).toBeTruthy()
    expect(screen.getByText('In use: 0.25 cores (50% of limit)')).toBeTruthy()
  })

  it('shows nothing without a sample', () => {
    row.data = undefined
    setup()
    expect(screen.queryByText(/In use/)).toBeNull()
  })
})
