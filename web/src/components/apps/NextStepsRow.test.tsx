import { render, screen, fireEvent } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { NextStepsRow } from './NextStepsRow'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'

const state = vi.hoisted(() => ({
  url: 'https://x.test',
  writable: true,
  rules: [] as unknown[],
  schedule: undefined as { schedule?: string } | undefined,
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ isFetched: true, data: state.schedule }),
}))
vi.mock('../overview/useAppUrl', () => ({ useAppUrl: () => state.url }))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => state.writable }),
}))
vi.mock('../../queries/alerts', () => ({
  useAlertRules: () => ({ isSuccess: true, data: state.rules }),
}))
vi.mock('../../queries/volumeBackupSchedule', () => ({
  volumeBackupScheduleQueryOptions: () => ({ queryKey: ['s'] }),
}))
vi.mock('../AddDomainsDialog', () => ({ AddDomainsDialog: () => null }))
vi.mock('../CreateAlertRuleDialog', () => ({
  CreateAlertRuleDialog: () => null,
}))

const ok = [{ status: 'succeeded' }] as DeployAttempt[]
const app = (extra: Partial<AppDetail> = {}) =>
  ({
    name: 'web',
    domains: [],
    volumes: [{ name: 'd' }],
    ...extra,
  }) as AppDetail

beforeEach(() => {
  sessionStorage.clear()
  state.url = 'https://x.test'
  state.writable = true
  state.rules = []
  state.schedule = undefined
})

describe('NextStepsRow', () => {
  it('shows all four chips when nothing is done', () => {
    render(<NextStepsRow app={app()} attempts={ok} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(4)
  })

  it('hides done steps and the whole row without a deploy', () => {
    state.rules = [{}]
    state.schedule = { schedule: '0 2 * * *' }
    render(<NextStepsRow app={app({ domains: ['a.test'] })} attempts={ok} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    render(<NextStepsRow app={app()} attempts={[]} />)
    expect(screen.getAllByRole('region')).toHaveLength(1)
  })

  it('read only sees only Open URL', () => {
    state.writable = false
    render(<NextStepsRow app={app()} attempts={ok} />)
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
  })

  it('hides backup without volumes', () => {
    render(<NextStepsRow app={app({ volumes: undefined })} attempts={ok} />)
    expect(screen.queryByText('nextSteps.setBackup')).toBeNull()
  })

  it('dismiss hides the row and persists', () => {
    render(<NextStepsRow app={app()} attempts={ok} />)
    fireEvent.click(screen.getByRole('button', { name: 'nextSteps.dismiss' }))
    expect(screen.queryByRole('region')).toBeNull()
    expect(sessionStorage.getItem('lr.nextSteps.dismissed')).toContain('web')
  })
})
