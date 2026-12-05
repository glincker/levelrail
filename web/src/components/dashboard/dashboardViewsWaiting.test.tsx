import { screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { DashboardViews } from './DashboardViews'

vi.mock('@/queries/setupGuide', async (original) => ({
  ...(await original()),
  useSetupGuide: () => ({ data: undefined, isLoading: true }),
}))
vi.mock('@/queries/customDashboards', async (original) => ({
  ...(await original()),
  useDashboards: () => ({ data: undefined, isLoading: true }),
}))

describe('DashboardViews while the setup guide is still loading', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('shows Start when Start is already the chosen tab', async () => {
    window.localStorage.setItem('dashboard.tab.v1', 'start')
    await renderInRouter(
      <DashboardViews start={<p>start panel</p>} hasApps appCount={5} />,
    )
    expect(screen.getByText('start panel')).toBeTruthy()
  })
})
