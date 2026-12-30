import { describe, expect, it } from 'vitest'
import {
  unrecoveredFailures,
  type NotificationDelivery,
} from './notificationChannel'

const row = (
  id: string,
  success: boolean,
  retry_of?: string,
): NotificationDelivery => ({
  id,
  channel_id: 'c1',
  trigger: 'alert-fired',
  success,
  created_at: '2026-01-01T00:00:00Z',
  retry_of,
})

describe('unrecoveredFailures', () => {
  it('skips recovered events and returns each other event once', () => {
    const got = unrecoveredFailures([
      row('a2', true, 'a'),
      row('b3', false, 'b'),
      row('b2', false, 'b'),
      row('b', false),
      row('a', false),
      row('c', false),
    ])
    expect(got.map((d) => d.id)).toEqual(['b3', 'c'])
  })
})
