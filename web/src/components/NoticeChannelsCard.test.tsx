import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { NoticeChannelsCard } from './NoticeChannelsCard'

const mutate = vi.fn()
vi.mock('@/queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({
    data: { settings: [{ key: 'outage.notify_channels', value: 'a' }] },
  }),
  useSetRuntimeSetting: () => ({ mutate, isPending: false, error: null }),
}))
vi.mock('@/queries/notificationChannels', () => ({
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
  beforeEach(() => mutate.mockClear())

  it('adds a server wide channel to the setting', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <NoticeChannelsCard
          settingKey="outage.notify_channels"
          title="Notify"
          description="One message."
          noChannels="None"
        />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByLabelText('Phone'))
    expect(mutate).toHaveBeenCalledWith({
      key: 'outage.notify_channels',
      value: 'a,b',
    })
    expect(screen.queryByLabelText('Project only')).toBeNull()
  })
})
