import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { PolicyForm } from './PolicyForm'

vi.mock('@/components/ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('../../queries/notificationChannels', () => ({
  useNotificationChannelsOptional: () => ({
    data: undefined,
    isError: true,
    isPending: false,
    refetch: vi.fn(),
  }),
}))

describe('PolicyForm', () => {
  it('offers a retry instead of saying there are no channels', async () => {
    render(
      <PolicyForm
        idPrefix="t"
        editable
        saving={false}
        onSave={vi.fn()}
        policy={{
          auto_upgrade: 'off',
          window_cron: '0 3 * * *',
          window_duration_seconds: 3600,
          window_timezone: 'UTC',
          backup_before: true,
          verify_after: true,
          revert_on_failure: true,
          notify: [],
          inherited: false,
        }}
      />,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})
