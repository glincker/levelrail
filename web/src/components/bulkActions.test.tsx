import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import '../i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { BuildRow } from '../queries/buildCenter'
import type { DatabaseListEntry } from '../types/databaseDetail'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { TestEveryRestore } from './backups/TestEveryRestore'
import { BuildsTable } from './builds/BuildsTable'
import { BackUpAllDatabases } from './databases/BackUpAllDatabases'
import { PreviewBulkClose } from './PreviewBulkClose'

const mocks = vi.hoisted(() => ({
  granted: [] as string[],
  triggerBackup: vi.fn(),
  teardown: vi.fn(),
  runDrill: vi.fn(),
}))

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({
    can: (ability: string) => mocks.granted.includes(ability),
  }),
}))
vi.mock('../queries/backupHistory', () => ({
  backupHistoryKeys: { all: (name: string) => [name] },
  triggerBackup: mocks.triggerBackup,
}))
vi.mock('../queries/previewEnvironments', () => ({
  previewEnvironmentKeys: { all: ['previews'] },
  teardownPreviewEnvironment: mocks.teardown,
}))
vi.mock('../queries/restoreDrillBatch', () => ({ runDrill: mocks.runDrill }))
vi.mock('../queries/buildCenter', () => ({
  useBuildAction: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../queries/buildQueue', () => ({
  useBuildQueue: () => ({ data: undefined }),
}))
vi.mock('./builds/BuildWhy', () => ({ BuildWhy: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <span>{children}</span>,
}))

function show(node: ReactNode) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      {node}
    </QueryClientProvider>,
  )
}

describe('bulk actions', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    mocks.granted = ['write', 'write:sensitive', 'deploy']
  })

  it('backs up each database and lists the skipped ones', async () => {
    mocks.triggerBackup.mockResolvedValue({})
    const db = (name: string, target?: string) =>
      ({
        name,
        engine: 'postgres',
        backup_target_id: target,
      }) as DatabaseListEntry
    show(<BackUpAllDatabases databases={[db('ok', 't'), db('bare')]} />)

    await userEvent.click(
      await screen.findByRole('button', { name: 'Back up all' }),
    )

    expect(
      await screen.findByText('bare: skipped, no backup target'),
    ).toBeInTheDocument()
    expect(screen.getByText('ok: backup started')).toBeInTheDocument()
    expect(mocks.triggerBackup).toHaveBeenCalledTimes(1)
  })

  it('confirms the preview numbers and reports a partial failure', async () => {
    mocks.teardown
      .mockResolvedValueOnce('removed')
      .mockRejectedValueOnce(new Error('boom'))
    const previews = [7, 8].map(
      (n) => ({ pr_number: n, branch: `b${n}` }) as PreviewEnvironment,
    )
    show(<PreviewBulkClose appName="web" previews={previews} />)

    await userEvent.click(
      await screen.findByRole('button', { name: 'Close previews' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByText('Removes previews #7, #8.'),
    ).toBeInTheDocument()
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Close 2' }),
    )

    expect(await screen.findByText('#8: boom')).toBeInTheDocument()
    expect(screen.getByText('Preview for PR #7 torn down.')).toBeInTheDocument()
  })

  it('tests restores and shows pass or fail per item', async () => {
    mocks.runDrill
      .mockResolvedValueOnce({ status: 'passed' })
      .mockResolvedValueOnce({ status: 'failed', error: 'corrupt' })
    const tiles = ['a', 'b'].map((key) => ({
      key,
      label: key,
      state: 'never' as const,
      backupId: key,
    }))
    show(<TestEveryRestore tiles={tiles} />)

    await userEvent.click(
      await screen.findByRole('button', { name: 'Test every restore' }),
    )

    expect(await screen.findByText('b: failed, corrupt')).toBeInTheDocument()
    expect(screen.getByText('a: passed')).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('2 of 2 tested')
  })

  it('hides cancel and retry without deploy rights', async () => {
    mocks.granted = []
    const row = {
      id: 'd1',
      app: 'web',
      status: 'failed',
      started_at: '2026-01-01T00:00:00Z',
      can_cancel: true,
      can_retry: true,
    } as BuildRow
    show(<BuildsTable rows={[row]} running={0} onFixCache={vi.fn()} />)

    expect(await screen.findByTestId('build-row-d1')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /retry/i })).toBeNull()
    expect(screen.queryByRole('button', { name: /cancel/i })).toBeNull()
  })
})
