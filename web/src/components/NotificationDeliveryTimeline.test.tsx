import { render, screen } from '@testing-library/react'
import { beforeAll, describe, expect, it } from 'vitest'
import i18n from '../i18n'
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
  beforeAll(() => i18n.loadNamespaces(['settings', 'alertSetup']))

  it('bounds the dots and marks failures', () => {
    const rows = Array.from({ length: TIMELINE_ATTEMPTS + 5 }, (_, i) =>
      make(i, i !== 0),
    )
    render(<NotificationDeliveryTimeline deliveries={rows} />)
    const items = screen.getAllByRole('listitem')
    expect(items).toHaveLength(TIMELINE_ATTEMPTS)
    expect(items[items.length - 1]?.getAttribute('data-outcome')).toBe('failed')
  })

  it('shows a held alert as held, not failed', () => {
    const row = {
      ...make(0, false),
      trigger: 'alert-held',
      error: 'alerting: routed channel is in quiet hours',
    }
    render(<NotificationDeliveryTimeline deliveries={[row]} />)
    const item = screen.getByRole('listitem')
    expect(item.getAttribute('data-outcome')).toBe('held')
    expect(item.textContent).toBe('Held')
    expect(item.title).toContain('quiet hours')
  })
})
