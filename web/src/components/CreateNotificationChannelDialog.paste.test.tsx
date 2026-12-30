import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { CreateNotificationChannelDialog } from './CreateNotificationChannelDialog'

const idle = () => ({
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  isError: false,
})
vi.mock('../queries/notificationChannels', () => ({
  useCreateNotificationChannel: () => idle(),
  useTestNotificationChannel: () => idle(),
}))

const fields = ['name', 'kind', 'notify_url'].map((id) => ({
  id,
  key: id,
  type: 'string',
  label_key: id,
  help_key: 'h',
}))

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#channel-${id}`)?.value
const checked = (name: RegExp) =>
  screen.getByRole('radio', { name }).getAttribute('aria-checked')

async function open() {
  vi.stubGlobal('fetch', () =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          name: 'notification-channels',
          fields,
          experimental: [],
        }),
      ),
    ),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <CreateNotificationChannelDialog />
      </QueryClientProvider>
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Connect channel' }))
  await waitFor(() => expect(value('notify_url')).toBe(''))
}

describe('CreateNotificationChannelDialog paste', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('switches kind for a Slack URL, keeps a typed name and undoes', async () => {
    await open()
    fireEvent.change(document.querySelector('#channel-name') as Element, {
      target: { value: 'Team' },
    })
    pasteInto('Paste a webhook URL', 'https://hooks.slack.com/services/T/B/x')
    expect(checked(/Slack/)).toBe('true')
    expect(value('name')).toBe('Team')
    expect(value('notify_url')).toBe('https://hooks.slack.com/services/T/B/x')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(checked(/Slack/)).toBe('false')
    expect(value('notify_url')).toBe('')
  })

  it('changes nothing for unknown text', async () => {
    await open()
    pasteInto('Paste a webhook URL', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(value('notify_url')).toBe('')
  })
})
