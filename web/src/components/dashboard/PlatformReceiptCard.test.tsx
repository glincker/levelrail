import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import '../../i18n'
import { PlatformReceiptCard } from './PlatformReceiptCard'

const count = { status: 'measured', count: 0 }
vi.mock('@tanstack/react-query', () => ({
  queryOptions: (o: object) => o,
  useQuery: () => ({
    data: {
      idle_sleep: {
        status: 'measured',
        sleeps: 0,
        asleep_seconds: 0,
        memory_gib_hours: null,
      },
      wakes: { status: 'measured', wakes: 0, p95_ms: null },
      unhealthy_restarts: count,
      stopped_restarts: count,
      auto_rollbacks: { status: 'at_least', count: 3 },
      restore_proven_backups: count,
      requests_served_on_wake: { status: 'not_measured', count: 0 },
    },
  }),
}))

describe('PlatformReceiptCard', () => {
  it('marks missing figures and lower bounds', async () => {
    render(<PlatformReceiptCard />)
    expect(await screen.findByText('At least 3')).toBeInTheDocument()
    // Memory, wake time and requests served have no record.
    expect(screen.getAllByText('not measured')).toHaveLength(3)
  })
})
