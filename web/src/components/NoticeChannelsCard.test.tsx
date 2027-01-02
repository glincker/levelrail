import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { NoticeChannelsCard } from './NoticeChannelsCard'

const mutate = vi.fn()
const sendTest = vi.fn()
vi.mock('@/queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({
    data: { settings: [{ key: 'outage.notify_channels', value: 'a' }] },
  }),
  useSetRuntimeSetting: () => ({ mutate, isPending: false, error: null }),
}))
vi.mock('@/queries/notificationChannels', () => ({
  useTestExistingNotificationChannel: () => ({
    mutate: sendTest,
    isPending: false,
    isSuccess: false,
    isError: false,
  }),
  notificationChannelListQueryOptions: () => ({
    queryKey: ['notice-channels'],
    queryFn: () =>
      Promise.resolve([
        { id: 'a', name: 'Ops' },
        { id: 'b', name: 'Phone' },
        { id: 'p', name: 'Project only', project_id: 'x' },
      ]),
  }),
}))

describe('NoticeChannelsCard', () => {
  beforeEach(() => {
    mutate.mockClear()
    sendTest.mockClear()
  })

  const renderCard = () =>
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <NoticeChannelsCard
            settingKey="outage.notify_channels"
            title="Notify"
            description="One message."
            noChannels="None"
          />
        </AllI18n>
      </QueryClientProvider>,
    )

  it('adds a server wide channel to the setting', async () => {
    renderCard()
    fireEvent.click(await screen.findByLabelText('Phone'))
    expect(mutate).toHaveBeenCalledWith({
      key: 'outage.notify_channels',
      value: 'a,b',
    })
    expect(screen.queryByLabelText('Project only')).toBeNull()
  })

  it('offers a test send for each chosen channel only', async () => {
    renderCard()
    fireEvent.click(await screen.findByRole('button', { name: /test/i }))
    expect(screen.getAllByRole('button', { name: /test/i })).toHaveLength(1)
    expect(sendTest).toHaveBeenCalledWith('a')
    expect(mutate).not.toHaveBeenCalled()
  })
})
