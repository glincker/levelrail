import { screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { NoChannelsLink } from './NoChannelsLink'

it('links to the notification channel settings', async () => {
  await renderInRouter(<NoChannelsLink />)
  expect(
    await screen.findByRole('link', { name: 'Add a channel' }),
  ).toHaveAttribute('href', '/settings/notification-channels')
})
