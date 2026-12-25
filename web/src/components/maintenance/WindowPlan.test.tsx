import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { MaintenancePlan } from '../../queries/scheduledMaintenance'
import { WindowPlan } from './WindowPlan'

const run = {
  kind: 'task',
  resource_type: 'app',
  targets: ['web'],
  label: 'sync',
  command: 'levelrail-cli jobs pause web sync',
}

const PLAN: MaintenancePlan = {
  quiet: [{ group: 'crash_loop', kinds: ['crashloop'] }],
  shared_firing: [{ group: 'certificate', kinds: ['cert_expiry'] }],
  still_firing: [{ group: 'backup', kinds: ['backup_failed'] }],
  apps: ['web'],
  hidden_apps: 2,
  silence_allowed: true,
  scheduled: [
    { ...run, at: '2030-01-01T02:00:00Z' },
    { ...run, at: '2030-01-01T02:05:00Z' },
  ],
  truncated: false,
}

function renderPlan(silence: boolean, plan = PLAN) {
  renderWithQueryI18n(
    <WindowPlan plan={plan} pending={false} failed={false} silence={silence} />,
  )
}

describe('WindowPlan', () => {
  it('lists what goes quiet, what still fires and one row per schedule', () => {
    renderPlan(true)
    expect(screen.getByText('Crash loop')).toBeInTheDocument()
    expect(screen.getByText('Certificate')).toBeInTheDocument()
    expect(screen.getByText('Backup')).toBeInTheDocument()
    expect(screen.getByText('Apps covered: 3')).toBeInTheDocument()
    expect(
      screen.getAllByRole('button', { name: /Copy pause command/ }),
    ).toHaveLength(1)
    expect(screen.getByText(/2 runs in total/)).toBeInTheDocument()
  })

  it('says all alerts fire without a silence, and that nothing is scheduled', () => {
    renderPlan(false, { ...PLAN, scheduled: [] })
    expect(screen.getByText('All alerts keep firing.')).toBeInTheDocument()
    expect(screen.queryByText('Crash loop')).not.toBeInTheDocument()
    expect(
      screen.getByText('Nothing is scheduled in this window.'),
    ).toBeInTheDocument()
  })
})
