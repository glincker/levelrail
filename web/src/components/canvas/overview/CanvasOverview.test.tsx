import { cleanup, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { CanvasOverview } from './CanvasOverview'

vi.mock('../../../queries/failedDeploys', () => ({
  failedDeploysQueryOptions: () => ({
    queryKey: ['failed'],
    queryFn: () => Promise.reject(new Error('down')),
  }),
}))
vi.mock('../zones/useZoneModel', () => ({
  useZoneModel: () => ({
    pending: false,
    workloads: [],
    servers: [],
    zones: [],
    domainRisks: [],
    coverage: { data: { resources: [] }, isError: false },
    allocations: {},
  }),
}))
vi.mock('./OverviewDeploys', () => ({ OverviewDeploys: () => null }))

afterEach(cleanup)

describe('CanvasOverview headline', () => {
  it('does not claim health when a check failed', async () => {
    await renderInRouter(
      <CanvasOverview
        projectId="p1"
        nodes={[{ id: 'a', kind: 'app', label: 'web' } as never]}
        wall={false}
        immersive={false}
        toolbar={null}
        onPresent={vi.fn()}
        onExitPresent={vi.fn()}
        onDrill={vi.fn()}
      />,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
    expect(screen.getByText('Some checks are unavailable')).toBeTruthy()
    expect(screen.queryByText('Everything looks healthy')).toBeNull()
  })
})
