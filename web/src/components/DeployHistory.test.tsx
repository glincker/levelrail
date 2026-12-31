import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '../test/testQueryClient'
import type { DeployAttempt } from '../types/deployAttempt'
import { summarizeDeploys } from '../lib/deployHistorySummary'
import { DeployAttemptRow } from './DeployAttemptRow'
import { DeployHistoryStrip } from './deployHistory/DeployHistoryStrip'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to ?? ''} {...rest}>
        {children}
      </a>
    ),
  }
})
vi.mock('../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({ isPending: false, mutate: vi.fn() }),
  useCancelDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../queries/publishLock', () => ({
  usePublishLockActions: () => ({
    publish: { mutate: vi.fn() },
    rollbackAndLock: { isPending: false, mutate: vi.fn() },
  }),
}))
vi.mock('../queries/badRelease', () => ({
  useBadRelease: () => ({
    data: undefined,
    isFetching: false,
    refetch: vi.fn(),
  }),
}))
vi.mock('./BuildTrendCard', () => ({ BuildTrendCard: () => null }))
vi.mock('./DeployWhyPanel', () => ({
  DeployWhyBody: () => <p>why body</p>,
  DeployWhyPanel: () => null,
}))

const failed: DeployAttempt = {
  id: 'dep_bad',
  service_name: 'web',
  image: 'web:2',
  status: 'failed',
  started_at: '2026-09-24T10:00:00Z',
  failure: {
    code: 'ExitedDuringReadiness',
    cause: 'The container exited while starting',
    suggested_fix: 'Check the start command',
    failing_step: 'readiness',
    log_excerpt: 'boom',
  },
} as DeployAttempt

describe('failed deploy row', () => {
  it('shows the cause once and switches tabs on expand', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <DeployAttemptRow
            appName="web"
            attempt={failed}
            isLatestAttempt
            conditions={[]}
            isSelected={false}
            onToggleSelected={vi.fn()}
            protectedEnv={undefined}
            ackProtected={false}
            comparing={false}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    // One copy per breakpoint: inline at md and up, second line below.
    expect(screen.getAllByText(/exited while starting/)).toHaveLength(2)
    fireEvent.click(screen.getByRole('button', { name: /Show details/ }))
    expect(
      screen.getAllByText(/exited while starting/).length,
    ).toBeLessThanOrEqual(3)
    expect(screen.getAllByText(/Check the start command/)).toHaveLength(1)
    fireEvent.click(screen.getByRole('tab', { name: 'Excerpt' }))
    expect(screen.getByText('boom')).toBeTruthy()
    fireEvent.click(screen.getByRole('tab', { name: 'Why' }))
    expect(screen.getByText('why body')).toBeTruthy()
  })
})

describe('deploy history strip', () => {
  const ok: DeployAttempt = {
    ...failed,
    id: 'dep_ok',
    status: 'succeeded',
    failure: undefined,
    live: true,
  }
  const summary = summarizeDeploys([failed, ok])
  function strip(
    compareSearch: { from: string; to: string } | null,
    selectedCount: number,
  ) {
    return (
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <DeployHistoryStrip
            appName="web"
            summary={summary}
            kind="all"
            onKind={vi.fn()}
            filtersOpen={false}
            onToggleFilters={vi.fn()}
            compareSearch={compareSearch}
            selectedCount={selectedCount}
            onPreselect={vi.fn()}
            onRollbackLastGood={vi.fn()}
            rollbackBlocked={false}
          />
        </QueryClientProvider>
      </AllI18n>
    )
  }

  it('disables compare until two rows are selected', () => {
    const { unmount } = render(strip(null, 1))
    expect(
      screen.getByRole('button', { name: 'Compare releases' }),
    ).toHaveAttribute('aria-disabled', 'true')
    unmount()
    render(strip({ from: 'dep_ok', to: 'dep_bad' }, 2))
    expect(screen.getByRole('link', { name: 'Compare releases' })).toBeTruthy()
  })

  it('shows the success rate', () => {
    render(strip(null, 0))
    expect(screen.getByText('50%')).toBeTruthy()
  })
})
