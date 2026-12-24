import type { QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  add: vi.fn<(options: { title: string; type: string }) => string>(() => 'p'),
  close: vi.fn(),
  history: vi.fn(),
  trigger: vi.fn(),
  database: vi.fn(),
  drills: vi.fn(),
  startDrill: vi.fn(),
  runTask: vi.fn(),
  jobRun: vi.fn(),
}))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: mocks.add, close: mocks.close },
}))
vi.mock('../queries/attentionFeed', () => ({
  attentionFeedKeys: { all: ['feed'] },
}))
vi.mock('../queries/backupHistory', () => ({
  backupHistoryKeys: { list: (name: string) => ['history', name] },
  fetchBackupHistory: mocks.history,
  triggerBackup: mocks.trigger,
}))
vi.mock('../queries/backupProtection', () => ({
  backupProtectionKeys: { all: ['protection'] },
  fetchBackupDrills: mocks.drills,
  startBackupDrill: mocks.startDrill,
}))
vi.mock('../queries/scheduledTasks', () => ({
  scheduledTaskKeys: { all: (app: string) => ['tasks', app] },
  runScheduledTaskNow: mocks.runTask,
  fetchJobRun: mocks.jobRun,
}))
vi.mock('../queries/databases', () => ({ fetchDatabase: mocks.database }))

const client = {
  invalidateQueries: vi.fn(),
} as unknown as QueryClient
const t = ((key: string) => key) as unknown as TFunction<'dashboard'>

async function run(kind: 'backup-now' | 'drill-now') {
  const { runRowAction } = await import('./rowRuns')
  const done = runRowAction(kind, 'db1', client, t)
  await vi.runAllTimersAsync()
  await done
  return mocks.add.mock.calls.at(-1)?.[0]
}

describe('runRowAction', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.values(mocks).forEach((m) => m.mockClear())
  })

  it('reports the outcome of the backup this run started', async () => {
    mocks.database.mockResolvedValue({ backup_target_id: 't1' })
    mocks.trigger.mockResolvedValue({ id: 'new' })
    mocks.history.mockResolvedValue([
      { id: 'new', status: 'failed', error: 'denied' },
      { id: 'old', status: 'succeeded' },
    ])
    expect(await run('backup-now')).toMatchObject({
      title: 'problems.run.backupFailed',
      type: 'error',
    })
    expect(mocks.trigger).toHaveBeenCalledWith('db1', { target_id: 't1' })
  })

  it('fails a backup whose record never appears', async () => {
    mocks.database.mockResolvedValue({ backup_target_id: 't1' })
    mocks.trigger.mockResolvedValue({ id: 'new' })
    mocks.history.mockResolvedValue([{ id: 'old', status: 'succeeded' }])
    expect(await run('backup-now')).toMatchObject({
      title: 'problems.run.backupFailed',
      type: 'error',
    })
  })

  it('refuses a drill when there is no successful backup', async () => {
    mocks.history.mockResolvedValue([{ id: 'a', status: 'failed' }])
    expect(await run('drill-now')).toMatchObject({
      title: 'problems.run.noBackup',
      type: 'error',
    })
    expect(mocks.startDrill).not.toHaveBeenCalled()
  })
})

describe('runTaskAction', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.values(mocks).forEach((m) => m.mockClear())
  })

  it('reports the outcome of the run it started', async () => {
    mocks.runTask.mockResolvedValue({ run_id: 'r2' })
    mocks.jobRun
      .mockResolvedValueOnce({ status: 'running' })
      .mockResolvedValue({ status: 'failed' })
    const { runTaskAction } = await import('./rowRuns')
    const done = runTaskAction('web', 't1', client, t)
    await vi.runAllTimersAsync()
    await done
    expect(mocks.jobRun).toHaveBeenLastCalledWith('web', 't1', 'r2')
    expect(mocks.add.mock.calls.at(-1)?.[0]).toMatchObject({
      title: 'problems.run.taskFailed',
      type: 'error',
    })
  })
})
