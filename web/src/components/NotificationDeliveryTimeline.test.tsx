import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import {
  NotificationDeliveryTimeline,
  TIMELINE_ATTEMPTS,
} from './NotificationDeliveryTimeline'

const make = (i: number, success: boolean) => ({
  id: `d${i}`,
  channel_id: 'c',
  trigger: 'test',
  success,
  error: success ? undefined : 'status 500',
  created_at: new Date(Date.now() - i * 60_000).toISOString(),
})

describe('NotificationDeliveryTimeline', () => {
  it('bounds the dots and marks failures', () => {
    const rows = Array.from({ length: TIMELINE_ATTEMPTS + 5 }, (_, i) =>
      make(i, i !== 0),
    )
    render(<NotificationDeliveryTimeline deliveries={rows} />)
    const items = screen.getAllByRole('listitem')
    expect(items).toHaveLength(TIMELINE_ATTEMPTS)
    expect(items[items.length - 1]?.getAttribute('data-outcome')).toBe('failed')
  })
})
