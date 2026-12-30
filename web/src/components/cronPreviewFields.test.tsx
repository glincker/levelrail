import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ScheduledDeployCard } from './ScheduledDeployCard'
import { ComposeUpdatesCard } from './ComposeUpdatesCard'
import { PolicyForm } from './databaseUpgrades/PolicyForm'
import { BaseBackupScheduleField } from './BaseBackupScheduleField'
import { ProtectAllDialog } from './backups/ProtectAllDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

function stubFetch(body: unknown) {
  vi.stubGlobal(
    'fetch',
    // The schedule history is a list, unlike every other body here.
    vi.fn((input: RequestInfo | URL) =>
      Promise.resolve(
        Response.json(
          (input instanceof Request ? input.url : input.toString()).includes(
            '/history',
          )
            ? []
            : body,
        ),
      ),
    ),
  )
}

describe('next runs preview', () => {
  it('follows the zone typed for a scheduled deploy', async () => {
    stubFetch({ cron: '0 3 * * *', timezone: 'UTC', enabled: true })
    renderWithQueryI18n(<ScheduledDeployCard appName="web" />)
    expect(await screen.findByText('Next runs (UTC)')).toBeInTheDocument()
    fireEvent.change(document.getElementById('schedule-tz') as HTMLElement, {
      target: { value: 'Europe/Paris' },
    })
    expect(screen.getByText('Next runs (Europe/Paris)')).toBeInTheDocument()
  })

  it('shows the compose update window in UTC', async () => {
    stubFetch({
      revision: 1,
      services: [],
      policy: { auto: true, window_cron: '0 3 * * *', window_minutes: 60 },
    })
    renderWithQueryI18n(<ComposeUpdatesCard appId="web" />)
    await userEvent.click(screen.getByRole('button', { name: /check/i }))
    expect(await screen.findByText('Next runs (UTC)')).toBeInTheDocument()
  })

  it('uses the upgrade policy zone', () => {
    stubFetch([])
    renderWithQueryI18n(
      <PolicyForm
        idPrefix="p"
        editable
        saving={false}
        onSave={vi.fn()}
        policy={{
          auto_upgrade: 'patch',
          window_cron: '0 2 * * 0',
          window_duration_seconds: 3600,
          window_timezone: 'Europe/Paris',
          backup_before: true,
          verify_after: true,
          revert_on_failure: true,
          notify: [],
          inherited: false,
        }}
      />,
    )
    expect(screen.getByText('Next runs (Europe/Paris)')).toBeInTheDocument()
  })

  it('previews the base backup cron only once it parses', () => {
    renderWithQueryI18n(
      <BaseBackupScheduleField databaseName="db" schedule="" targetId="" />,
    )
    expect(screen.queryByText('Next runs (UTC)')).toBeNull()
    fireEvent.change(document.getElementById('base-backup-cron') as Element, {
      target: { value: '0 4 * * *' },
    })
    expect(screen.getByText('Next runs (UTC)')).toBeInTheDocument()
  })

  it('previews the protect all schedule', async () => {
    stubFetch({ plan: [] })
    renderWithQueryI18n(
      <ProtectAllDialog
        open
        onOpenChange={vi.fn()}
        targets={[{ id: 't1', name: 'offsite', provider: 's3' }]}
        defaults={{ schedule: '0 3 * * *', retain: 7, retain_days: 0 }}
        scratchCount={0}
      />,
    )
    expect(await screen.findByText('Next runs (UTC)')).toBeInTheDocument()
  })
})
