import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { FixActionProps } from './shared'
import { RunScheduleAction } from './RunScheduleAction'
import { RunSqlScheduleAction } from './RunSqlScheduleAction'
import { VerifyBackupAction } from './VerifyBackupAction'

const m = vi.hoisted(() => ({
  verify: vi.fn(),
  verifyArgs: vi.fn(),
  restart: vi.fn(),
  check: vi.fn(),
  runSql: vi.fn(),
  push: vi.fn(),
}))
const idle = { isPending: false, isSuccess: false, error: null }

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({ history: { push: m.push } }),
}))
vi.mock('@tanstack/react-query', () => ({
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@/queries/backupVerification', () => ({
  useVerifyBackup: (...args: string[]) => {
    m.verifyArgs(...args)
    return { ...idle, mutate: m.verify }
  },
}))
vi.mock('@/queries/apps', () => ({
  useRestartApp: () => ({ ...idle, mutate: m.restart }),
  useStopApp: () => ({ ...idle, mutate: vi.fn() }),
  useStartApp: () => ({ ...idle, mutate: vi.fn() }),
}))
vi.mock('@/queries/imageAutoUpdate', () => ({
  useCheckImageUpdate: () => ({ ...idle, mutate: m.check }),
}))
vi.mock('@/queries/sqlSchedules', () => ({
  isUnclearRun: () => false,
  mayHaveStarted: () => false,
  sqlScheduleKeys: { all: () => [] },
  useRunSqlSchedule: () => ({ ...idle, mutate: m.runSql }),
  useSqlSchedules: () => ({
    data: [
      { id: 's1', name: 'purge', writes: true, enabled: true, sql: 'DELETE' },
    ],
    error: null,
  }),
}))

function props(params: Record<string, string>, link?: string): FixActionProps {
  const feed = { params, link, subject: 'thing' }
  return {
    feed: feed as unknown as FixActionProps['feed'],
    item: {} as FixActionProps['item'],
  }
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('schedule and backup fix buttons', () => {
  it('verifies the named backup, and hides without its params', async () => {
    const { container, rerender } = render(
      <VerifyBackupAction {...props({ database: 'db' })} />,
    )
    expect(container).toBeEmptyDOMElement()
    rerender(
      <VerifyBackupAction {...props({ database: 'db', history_id: 'h1' })} />,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(m.verifyArgs).toHaveBeenCalledWith('db', 'h1')
    expect(m.verify).toHaveBeenCalledOnce()
  })

  it('checks the image, confirms a restart, and falls back to the page link', async () => {
    const { rerender } = render(
      <RunScheduleAction {...props({ app: 'web', source: 'image_update' })} />,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(m.check).toHaveBeenCalledWith({ apply: false }, expect.anything())

    rerender(
      <RunScheduleAction {...props({ app: 'web', source: 'restart' })} />,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(m.restart).not.toHaveBeenCalled()
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'button',
      }),
    )
    expect(m.restart).toHaveBeenCalledWith('web', expect.anything())
  })

  it('opens the page for a source with no run endpoint', async () => {
    render(<RunScheduleAction {...props({ app: 'web' }, '/apps/web')} />)
    await userEvent.click(screen.getByRole('button'))
    expect(m.push).toHaveBeenCalledWith('/apps/web')
  })

  it('runs a writing SQL schedule only after the database name is typed', async () => {
    const { container, rerender } = render(
      <RunSqlScheduleAction {...props({ database: 'db' })} />,
    )
    expect(container).toBeEmptyDOMElement()
    rerender(
      <RunSqlScheduleAction
        {...props({ database: 'db', schedule_id: 's1' })}
      />,
    )
    await userEvent.click(screen.getByRole('button'))
    const dialog = within(screen.getByRole('dialog'))
    await userEvent.type(dialog.getByRole('textbox'), 'db')
    await userEvent.click(
      dialog.getByRole('button', { name: 'sqlSchedules:runNow' }),
    )
    expect(m.runSql).toHaveBeenCalledWith(
      { id: 's1', writes: true },
      expect.anything(),
    )
  })
})
