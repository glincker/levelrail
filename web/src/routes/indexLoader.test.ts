import { describe, expect, it, vi } from 'vitest'
import type { QueryClient } from '@tanstack/react-query'

vi.mock('../components/dashboard/DashboardHome', () => ({
  DashboardHome: () => null,
}))
vi.mock('../components/dashboard/DashboardSiteDrop', () => ({
  DashboardSiteDrop: () => null,
}))
vi.mock('../components/plugins/PanelHost', () => ({ PanelHost: () => null }))

import { Route } from './index'
import { appPanelQueryOptions } from '../queries/appPages'
import { nodeListQueryOptions } from '../queries/nodes'
import { backupReadinessQueryOptions } from '../queries/backupReadiness'
import { controlPlaneDrQueryOptions } from '../queries/controlPlaneDr'
import { resilienceReportQueryOptions } from '../queries/resilience'
import { setupGuideQueryOptions } from '../queries/setupGuide'
import { HOME_APPS_SHOWN } from '../components/dashboard/AppsPanel'

describe('home route loader', () => {
  it('starts the card queries without awaiting them', () => {
    const prefetchQuery = vi.fn(() => new Promise<void>(() => {}))
    const queryClient = { prefetchQuery } as unknown as QueryClient
    const loader = Route.options.loader as (a: {
      context: { queryClient: QueryClient }
    }) => unknown
    expect(loader({ context: { queryClient } })).toBeUndefined()
    const keys = prefetchQuery.mock.calls.map(
      (c) => (c as unknown as [{ queryKey: unknown }])[0].queryKey,
    )
    for (const opts of [
      appPanelQueryOptions(HOME_APPS_SHOWN),
      nodeListQueryOptions(),
      backupReadinessQueryOptions(),
      controlPlaneDrQueryOptions(),
      resilienceReportQueryOptions(),
      setupGuideQueryOptions(),
    ]) {
      expect(keys).toContainEqual(opts.queryKey)
    }
    expect(prefetchQuery.mock.calls.length).toBeGreaterThanOrEqual(10)
  })
})
