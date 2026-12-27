import '@/test/allI18n'
import { renderWithQuery } from '../../../test/renderWithQuery'
import { fireEvent, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import dbBranches from '../../../locales/en/dbBranches.json'
import jobs from '../../../locales/en/jobs.json'
import type { BranchRefresh } from '../../../queries/databaseBranches'
import { BranchRefreshDialog } from './BranchRefreshDialog'

const state = vi.hoisted(() => {
  const query: { data: unknown; error: Error | null } = {
    data: undefined,
    error: null,
  }
  return Object.assign(query, { mutate: vi.fn() })
})

vi.mock('../../../queries/databaseBranches', async (orig) => ({
  ...(await orig<typeof import('../../../queries/databaseBranches')>()),
  useBranchRefresh: () => ({ data: state.data, error: state.error }),
  useBranchRefreshAction: () => ({
    mutate: state.mutate,
    error: null,
    isPending: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbBranches, jobs } },
  defaultNS: 'dbBranches',
  interpolation: { escapeValue: false },
})

const refresh: BranchRefresh = {
  available: true,
  masked: true,
  min_interval: '1h0m0s',
  schedule: { cron: '0 3 * * *', timezone: 'UTC', enabled: true },
  runs: [],
}

function open() {
  renderWithQuery(
    <I18nextProvider i18n={i18n}>
      <BranchRefreshDialog database="shop" branch="staging" onClose={vi.fn()} />
    </I18nextProvider>,
  )
}
const confirm = (value: string) => {
  fireEvent.change(screen.getByLabelText('Type staging to confirm'), {
    target: { value },
  })
}

describe('BranchRefreshDialog', () => {
  beforeEach(() => {
    state.data = refresh
    state.error = null
    state.mutate.mockClear()
  })

  it('saves and runs only after the branch name is typed', () => {
    open()
    const save = screen.getByRole('button', { name: 'Save schedule' })
    const run = screen.getByRole('button', { name: 'Refresh now' })
    confirm('shop')
    expect(save).toBeDisabled()
    expect(run).toBeDisabled()
    confirm('staging')
    fireEvent.click(run)
    expect(state.mutate).toHaveBeenLastCalledWith(
      { kind: 'run' },
      expect.anything(),
    )
    fireEvent.click(save)
    expect(state.mutate).toHaveBeenLastCalledWith(
      { kind: 'set', cron: '0 3 * * *', timezone: 'UTC' },
      expect.anything(),
    )
  })

  it('says why a branch cannot be refreshed and still lets the schedule be removed', () => {
    state.data = {
      ...refresh,
      available: false,
      reason: 'the branch is protected',
      runs: [
        {
          id: 'r1',
          started_by: 'schedule',
          status: 'failed',
          reason: 'the branch kept its old data',
          duration_ms: 1,
          started_at: '2026-01-01T03:00:00Z',
        },
      ],
    } satisfies BranchRefresh
    open()
    expect(screen.getByText(/the branch is protected/)).toBeInTheDocument()
    expect(screen.getByText('the branch kept its old data')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh now' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Remove schedule' }))
    expect(state.mutate).toHaveBeenLastCalledWith(
      { kind: 'remove' },
      expect.anything(),
    )
  })

  it('names the new columns that paused the schedule', () => {
    state.data = {
      ...refresh,
      schedule: {
        cron: '0 3 * * *',
        timezone: 'UTC',
        enabled: false,
        paused_reason: 'server text',
        new_columns: ['public.users.phone', 'public.users.iban'],
      },
    } satisfies BranchRefresh
    open()
    expect(
      screen.getByText(/public\.users\.phone, public\.users\.iban/),
    ).toBeInTheDocument()
    expect(screen.queryByText('server text')).not.toBeInTheDocument()
  })

  it('shows a load error', () => {
    state.data = undefined
    state.error = new Error('offline')
    open()
    expect(screen.getByText(/offline/)).toBeInTheDocument()
  })
})
