import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import SleepSummaryCard from './SleepSummaryCard'
import '../../i18n'
import type { SleepFleet } from '../../queries/sleepFleet'

const state = vi.hoisted(() => ({
  fleet: undefined as SleepFleet | undefined,
}))

vi.mock('../../queries/sleepFleet', () => ({
  useSleepFleet: () => ({ data: state.fleet }),
}))
vi.mock('../../queries/resourceAdvisor', () => ({
  useAdvisorSummary: () => ({ data: { by_kind: { idle_app: 2 } } }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const app = (name: string, memory: number | null) => ({
  name,
  idle_minutes: 30,
  sleeping: true,
  memory_limit_bytes: 0,
  measured_memory_bytes: memory,
  wake_timing: { samples: 0 },
})

describe('SleepSummaryCard', () => {
  beforeEach(() => {
    state.fleet = undefined
  })

  it('is absent while no app has sleep on', () => {
    state.fleet = { enabled: 0, sleeping: 0, reclaimed_bytes: 0, apps: [] }
    const { container } = render(<SleepSummaryCard />)
    expect(container).toBeEmptyDOMElement()
  })

  it('shows measured figures and says when only part was measured', async () => {
    state.fleet = {
      enabled: 3,
      sleeping: 2,
      reclaimed_bytes: 100 << 20,
      asleep_seconds_7d: 7200,
      apps: [app('a', 100 << 20), app('b', null)],
    }
    render(<SleepSummaryCard />)
    expect(await screen.findByText('2 of 3 asleep')).toBeInTheDocument()
    expect(screen.getByText(/measured on 1 of 2/)).toBeInTheDocument()
    expect(screen.getByText(/last 7 days/)).toBeInTheDocument()
    expect(screen.getByText('View sleeping apps')).toBeInTheDocument()
    expect(screen.getByText('2 idle apps to review')).toBeInTheDocument()
  })

  it('says nothing about memory or time when unknown', () => {
    state.fleet = {
      enabled: 1,
      sleeping: 0,
      reclaimed_bytes: 0,
      asleep_seconds_7d: null,
      apps: [],
    }
    render(<SleepSummaryCard />)
    expect(screen.queryByText(/memory/)).not.toBeInTheDocument()
    expect(screen.queryByText(/7 days/)).not.toBeInTheDocument()
    expect(screen.queryByText('View sleeping apps')).not.toBeInTheDocument()
  })
})
