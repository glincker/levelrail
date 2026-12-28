import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { CreateNotificationChannelDialog } from './CreateNotificationChannelDialog'
import { EditNotificationChannelDialog } from './EditNotificationChannelDialog'
import type { NotificationChannel } from '../types/notificationChannel'

const { idle } = vi.hoisted(() => ({
  idle: () => ({ mutate: vi.fn(), reset: vi.fn(), isPending: false }),
}))

vi.mock('../queries/notificationChannels', () => ({
  useCreateNotificationChannel: idle,
  useUpdateNotificationChannel: idle,
  useTestNotificationChannel: idle,
  useTestExistingNotificationChannel: idle,
}))
vi.mock('./ChannelQuietHours', () => ({ ChannelQuietHours: () => null }))

const channel: NotificationChannel = {
  id: 'chn_1',
  name: 'Team',
  kind: 'generic',
  notify_url: 'https://hooks.example.com/***',
  enabled: true,
  interactive_approvals: false,
  has_interactive_secret: false,
  notify_device_login: false,
  notify_device_login_expired: false,
  created_at: '',
  updated_at: '',
}

async function open(ui: React.ReactElement, trigger: string) {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>
    </AllI18n>,
  )
  await userEvent.click(screen.getByText(trigger))
  await screen.findByRole('dialog')
}

const pressOutside = (slot: string) =>
  userEvent.click(document.querySelector<HTMLElement>(`[data-slot="${slot}"]`)!)

const closed = () =>
  waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

describe('notification channel forms and outside press', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve({
              name: 'notification-channels',
              fields: ['name', 'kind'].map((id) => ({
                id,
                key: id,
                type: 'string',
                label_key: id,
                help_key: 'h',
              })),
              experimental: [],
            }),
        } as unknown as Response),
      ),
    )
  })
  afterEach(() => vi.unstubAllGlobals())

  it('create: a clean form closes', async () => {
    await open(<CreateNotificationChannelDialog />, 'Connect channel')
    await pressOutside('dialog-overlay')
    await closed()
  })

  it('create: a half filled form stays open', async () => {
    await open(<CreateNotificationChannelDialog />, 'Connect channel')
    await userEvent.click(await screen.findByRole('radio', { name: /Slack/ }))
    await pressOutside('dialog-overlay')
    expect(screen.getByRole('dialog')).toBeVisible()
  })

  it('edit: a clean form closes', async () => {
    await open(<EditNotificationChannelDialog channel={channel} />, 'Edit')
    await pressOutside('dialog-overlay')
    await closed()
  })

  it('edit: a changed form stays open', async () => {
    await open(<EditNotificationChannelDialog channel={channel} />, 'Edit')
    await userEvent.type(screen.getByDisplayValue('Team'), ' two')
    await pressOutside('dialog-overlay')
    expect(screen.getByRole('dialog')).toBeVisible()
  })
})
