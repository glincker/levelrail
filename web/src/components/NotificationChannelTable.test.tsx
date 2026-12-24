import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import { NotificationChannelTable } from './NotificationChannelTable'

vi.mock('./notifications/TestChannelsDialog', () => ({
  default: () => <p>test all dialog</p>,
}))

describe('NotificationChannelTable', () => {
  it('opens the test all dialog on demand', async () => {
    await renderInRouter(
      <NotificationChannelTable
        channels={[
          {
            id: 'a',
            name: 'ops',
            kind: 'slack',
            notify_url: 'https://example.test/x',
            enabled: true,
            interactive_approvals: false,
            has_interactive_secret: false,
            notify_device_login: false,
            notify_device_login_expired: false,
            created_at: '2026-01-01T00:00:00Z',
            updated_at: '2026-01-01T00:00:00Z',
          },
        ]}
      />,
    )
    expect(screen.queryByText('test all dialog')).not.toBeInTheDocument()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Test all' }),
    )
    expect(await screen.findByText('test all dialog')).toBeInTheDocument()
  })
})
