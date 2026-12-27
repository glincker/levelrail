import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import type { AlertRoute } from '../../types/alertRoutes'
import type { NotificationChannel } from '../../types/notificationChannel'
import { Wrap } from './onboardingTestKit'
import { SendAlertsHere } from './SendAlertsHere'

let routes: Partial<AlertRoute>[] = []
const mutate = vi.fn()
vi.mock('../../queries/alertRoutes', () => ({
  useAlertRoutes: () => ({ data: routes }),
  useSaveAlertRoute: () => ({ mutate, isPending: false, isError: false }),
}))

const channel = { id: 'ch_1', name: 'Slack' } as NotificationChannel
const show = () =>
  render(
    <Wrap>
      <SendAlertsHere channel={channel} />
    </Wrap>,
  )

beforeEach(() => {
  routes = []
  mutate.mockClear()
})

it('creates a default route to the channel', () => {
  show()
  fireEvent.click(screen.getByRole('button'))
  expect(mutate).toHaveBeenCalledWith({
    body: expect.objectContaining({
      default: true,
      channel_id: 'ch_1',
    }) as unknown,
  })
})

it('hides the button when a default route already exists', () => {
  routes = [{ default: true, channel_id: 'ch_other' }]
  show()
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})
