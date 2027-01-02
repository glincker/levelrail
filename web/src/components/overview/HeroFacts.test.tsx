import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'
import { HeroFacts, TrafficRetry } from './HeroFacts'
import type { ResourceReading } from './useResourceReading'

const traffic = vi.hoisted(
  (): {
    value: { data: unknown; isError: boolean; refetch: () => unknown }
  } => ({
    value: { data: undefined, isError: false, refetch: vi.fn() },
  }),
)

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/components/kit', () => ({ RelativeTime: () => <span>ago</span> }))
vi.mock('../../queries/appContainers', () => ({
  useAppContainers: () => ({ data: null, isPending: false, isError: false }),
}))
vi.mock('../../queries/appTraffic', () => ({
  useAppTraffic: () => traffic.value,
}))

const app = { name: 'web', replicas: 1, suspended: false } as AppDetail
const reading: ResourceReading = {
  isPending: false,
  isError: false,
  cpuNow: null,
  memNow: null,
  memLimit: 0,
  cores: 0,
  cpuSeries: [],
  memSeries: [],
}

function facts(show = true) {
  return render(
    <HeroFacts
      app={app}
      reading={reading}
      showResources={show}
      showRequests={show}
    />,
  )
}

describe('HeroFacts', () => {
  beforeEach(() => {
    traffic.value = { data: undefined, isError: false, refetch: vi.fn() }
  })

  it('says never deployed and treats a null container list as none', () => {
    facts()
    expect(screen.getByText('heroFacts.never')).toBeInTheDocument()
    expect(screen.getByText('heroFacts.running')).toBeInTheDocument()
    expect(screen.getByText('heroFacts.noReading')).toBeInTheDocument()
  })

  it('does not call a deploy succeeded while it is still rolling out', () => {
    const latest = {
      status: 'succeeded',
      outcome: 'in_progress',
      started_at: '2027-01-01T00:00:00Z',
    } as DeployAttempt
    render(
      <HeroFacts
        app={app}
        latest={latest}
        reading={reading}
        showResources={false}
        showRequests={false}
      />,
    )
    expect(screen.getByText('state.rollingOut')).toBeInTheDocument()
    expect(screen.queryByText('state.succeeded')).toBeNull()
  })

  it('offers a retry when traffic cannot be read', () => {
    traffic.value = { data: undefined, isError: true, refetch: vi.fn() }
    render(<TrafficRetry app="web" />)
    expect(screen.getByText('trafficUnavailable')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'trafficRetry' }))
    expect(traffic.value.refetch).toHaveBeenCalled()
  })

  it('drops the live tiles for a stopped app', () => {
    facts(false)
    expect(screen.queryByText('heroFacts.requests')).toBeNull()
    expect(screen.queryByText('heroFacts.resources')).toBeNull()
  })
})
