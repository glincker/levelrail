import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { ReliabilityReportView } from './ReliabilityReportView'

afterEach(() => vi.unstubAllGlobals())

describe('reliability report', () => {
  it('shows totals and says when an app has no uptime probe', async () => {
    const report = {
      from: '2026-01-01',
      to: '2026-01-01',
      days: 1,
      apps: [
        {
          name: 'web',
          uptime_percent: null,
          deploys: 4,
          deploys_failed: 1,
          deploy_success_percent: 75,
          restarts: 2,
          oom_restarts: 0,
          alerts: 0,
          restore_state: 'none',
          restore_proven: 0,
          restore_total: 0,
          daily: [
            {
              day: '2026-01-01',
              deploys_ok: 3,
              deploys_failed: 1,
              restarts: 2,
              alerts: 0,
              uptime_percent: null,
            },
          ],
        },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify(report), { status: 200 })),
      ),
    )
    await renderInRouter(<ReliabilityReportView days={1} />)
    expect(await screen.findByText('Not on status page')).toBeTruthy()
    expect(screen.getAllByText('75.00%')).toHaveLength(2)
  })
})
