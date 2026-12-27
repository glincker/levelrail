import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ChatUrlHint } from './chatUrlHint'
import { chatWebhookKind } from './chatWebhookKind'

describe('ChatUrlHint', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('matches chat hosts only', () => {
    expect(chatWebhookKind('https://hooks.slack.com/services/a/b')).toBe(
      'slack',
    )
    expect(chatWebhookKind('https://discord.com/api/webhooks/1/x')).toBe(
      'discord',
    )
    for (const url of [
      'https://discord.com/channels/1',
      'https://hooks.slack.com.example.test/services/a',
      'https://example.test/?u=hooks.slack.com',
      'not a url',
    ]) {
      expect(chatWebhookKind(url)).toBeNull()
    }
  })

  it('makes a notification channel with the pasted URL', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(Response.json({ id: 'c', name: 'ops' })))
    vi.stubGlobal('fetch', fetchMock)
    const url = 'https://discord.com/api/webhooks/1/x'
    renderWithQueryI18n(<ChatUrlHint url={url} name="ops" />)
    fireEvent.click(
      screen.getByRole('button', {
        name: 'Make a notification channel instead',
      }),
    )
    await waitFor(() => {
      expect(screen.getByRole('link')).toBeDefined()
    })
    const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(JSON.parse(post?.[1]?.body as string)).toEqual({
      name: 'ops',
      kind: 'discord',
      notify_url: url,
    })
  })
})
