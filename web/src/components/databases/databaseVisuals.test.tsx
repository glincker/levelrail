import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SlowQueryEntry } from '../../types/slowQueries'
import type { WebhookDelivery } from '../../types/webhookDelivery'
import { DeliveryStrip } from '../DeliveryStrip'
import { SlowQueryChart } from '../SlowQueryChart'
import { BackupDayStrip } from './BackupDayStrip'
import { DatabaseDownloadLink } from './DatabaseDownloadLink'
import { RestoreEstimateLine } from './RestoreEstimateLine'

const m = vi.hoisted((): { days: unknown[]; estimate: unknown } => ({
  days: [],
  estimate: {},
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: object) => (o ? `${key} ${JSON.stringify(o)}` : key),
    i18n: { language: 'en' },
  }),
}))
vi.mock('../../queries/databaseInsights', () => ({
  useBackupDays: () => ({ data: { days: m.days } }),
  useRestoreEstimate: () => ({ data: m.estimate }),
  databaseInsightUrl: (name: string, path: string) => `/db/${name}/${path}`,
}))

const day = (date: string, succeeded: number, failed: number) => ({
  date,
  succeeded,
  failed,
  running: 0,
})
const slow = (n: number) =>
  ({
    timestamp: `2026-01-0${String(n)}T00:00:00Z`,
    duration_ms: n * 10,
  }) as SlowQueryEntry
const delivery = (id: string) =>
  ({ id, received_at: '2026-01-01T00:00:00Z' }) as WebhookDelivery

beforeEach(() => {
  m.days = []
  m.estimate = undefined
})

describe('database visuals', () => {
  it('charts slow queries only from two points', () => {
    const { container, rerender } = render(
      <SlowQueryChart entries={[slow(1)]} />,
    )
    expect(container).toBeEmptyDOMElement()
    rerender(<SlowQueryChart entries={[slow(2), slow(1), slow(3)]} />)
    expect(screen.getByText(/trendCaption.*30/)).toBeInTheDocument()
  })

  it('labels each backup day by outcome, and renders nothing when empty', () => {
    const { container, rerender } = render(<BackupDayStrip databaseName="d" />)
    expect(container).toBeEmptyDOMElement()
    m.days = [day('2026-01-01', 1, 1), day('2026-01-02', 0, 1)]
    rerender(<BackupDayStrip databaseName="d" />)
    expect(
      screen.getByText('Jan 1, 2026: days.state.mixed'),
    ).toBeInTheDocument()
    expect(
      screen.getByText('Jan 2, 2026: days.state.failed'),
    ).toBeInTheDocument()
  })

  it('states the restore estimate in seconds, minutes, or unknown', () => {
    m.estimate = { known: false }
    const { rerender } = render(<RestoreEstimateLine databaseName="d" />)
    expect(screen.getByText('estimate.unknown')).toBeInTheDocument()
    m.estimate = { known: true, median_seconds: 45, samples: 2 }
    rerender(<RestoreEstimateLine databaseName="d" />)
    expect(screen.getByText(/estimate\.seconds.*45/)).toBeInTheDocument()
    m.estimate = { known: true, median_seconds: 150, samples: 2 }
    rerender(<RestoreEstimateLine databaseName="d" />)
    expect(screen.getByText(/estimate\.minutes.*"value":3/)).toBeInTheDocument()
  })

  it('links the download', () => {
    render(<DatabaseDownloadLink databaseName="d" path="x" label="Get" />)
    expect(screen.getByRole('link', { name: 'Get' })).toHaveAttribute(
      'href',
      '/db/d/x',
    )
  })

  it('summarizes failed deliveries in words', () => {
    const failed = (d: WebhookDelivery) => d.id === 'b'
    const { container, rerender } = render(
      <DeliveryStrip deliveries={[]} isFailed={failed} />,
    )
    expect(container).toBeEmptyDOMElement()
    rerender(
      <DeliveryStrip
        deliveries={[delivery('a'), delivery('b')]}
        isFailed={failed}
      />,
    )
    expect(screen.getByText(/stripFailed/)).toBeInTheDocument()
    expect(
      screen.getByText(/stripSummary.*"failed":1,"total":2/),
    ).toBeInTheDocument()
  })
})
