import { describe, expect, it } from 'vitest'
import { parseWebhook } from './webhookKind'

describe('parseWebhook', () => {
  it.each([
    ['https://hooks.slack.com/services/T/B/x', 'slack'],
    ['https://discord.com/api/webhooks/1/x', 'discord'],
    ['https://api.telegram.org/bot1:x/sendMessage?chat_id=2', 'telegram'],
    ['https://ntfy.sh/alerts', 'ntfy'],
    ['https://example.com/hooks/x', null],
    ['https://hooks.slack.com.evil.test/services/x', null],
    ['http://hooks.slack.com/services/x', null],
  ])('reads %s', (url, kind) => {
    expect(parseWebhook(url)).toEqual({ url, kind })
  })

  it.each(['', 'hello', 'ftp://x/y', 'https://', 'https://a b'])(
    'refuses %j',
    (text) => {
      expect(parseWebhook(text)).toBeNull()
    },
  )
})
