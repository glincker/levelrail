import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import {
  getProjectScope,
  resetProjectScopeForTests,
  setProjectScope,
} from '../../lib/projectScope'
import { getTeamScope, setTeamScope } from '../../lib/teamScope'
import { projectKeys } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import { ScopePicker } from './ScopePicker'

vi.mock('../../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => [],
}))
vi.mock('../../lib/experimental', () => ({ isFeatureVisible: () => false }))
vi.mock('../../queries/globalEnvironments', () => ({
  useGlobalEnvironments: () => ({ data: [] }),
}))

function show() {
  const qc = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  qc.setQueryData(projectKeys.list(), [
    { id: 'p1', name: 'Web', org_id: 'o1' },
    { id: 'p2', name: 'Api', org_id: 'o1' },
  ])
  qc.setQueryData(teamListQueryOptions().queryKey, [])
  return render(
    <QueryClientProvider client={qc}>
      <AllI18n>
        <ScopePicker />
      </AllI18n>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  resetProjectScopeForTests()
  setTeamScope({ team: '', project: '' })
})

describe('ScopePicker', () => {
  it('clears the active scope with one button', () => {
    setProjectScope('p1')
    show()
    fireEvent.click(screen.getByRole('button', { name: 'Clear scope' }))
    expect(getProjectScope()).toBe('')
    expect(screen.queryByRole('button', { name: 'Clear scope' })).toBeNull()
  })

  it('folds the old project cookie into the page scope', () => {
    setTeamScope({ team: '', project: 'p2' })
    show()
    expect(getProjectScope()).toBe('p2')
    expect(getTeamScope().project).toBe('')
  })
})
