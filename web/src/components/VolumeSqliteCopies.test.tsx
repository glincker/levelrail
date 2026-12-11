import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { VolumeBackupScheduleRecord } from '../queries/volumeBackupSchedule'
import { VolumeSqliteCopies } from './VolumeSqliteCopies'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const schedule: VolumeBackupScheduleRecord = {
  service_name: 'web',
  volume_name: 'data',
  target_id: 't1',
  schedule: '0 3 * * *',
  retain: 5,
  retain_days: 0,
}

function renderCopies(overrides: Partial<VolumeBackupScheduleRecord>) {
  return renderWithQueryI18n(
    <VolumeSqliteCopies
      appName="web"
      volumeName="data"
      schedule={{ ...schedule, ...overrides }}
    />,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('VolumeSqliteCopies', () => {
  it('offers no switch until a database path is saved', () => {
    renderCopies({})
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })

  it('turns copies on while keeping the schedule', async () => {
    const fetchMock = vi.fn((_input: string, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve(JSON.parse(init?.body as string)),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderCopies({ sqlite_path: 'app.db' })

    await userEvent.click(screen.getByRole('switch'))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1]?.body as string)).toEqual({
      target_id: 't1',
      schedule: '0 3 * * *',
      retain: 5,
      retain_days: 0,
      sqlite_path: 'app.db',
      continuous: true,
    })
  })

  it('shows the loss window in minutes, the last copy and its error', () => {
    renderCopies({
      sqlite_path: 'app.db',
      continuous: true,
      continuous_interval_seconds: 300,
      continuous_last_copy_at: '2026-12-10T10:00:00Z',
      continuous_last_bytes: 2048,
      continuous_last_error: 'disk full',
    })
    expect(
      screen.getByText('A restore can lose up to 5 minutes of writes.'),
    ).toBeInTheDocument()
    expect(screen.getByText('Last copy failed: disk full')).toBeInTheDocument()
    expect(screen.getByText('Size')).toBeInTheDocument()
  })
})
