import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RecoveryDrillCard } from './RecoveryDrillCard'

const summary = {
  id: 'd1',
  status: 'passed',
  trigger: 'manual',
  started_by: 'dana',
  started_at: '2026-12-29T10:00:00Z',
  finished_at: '2026-12-29T10:07:00Z',
  proven: 1,
  failed: 0,
  not_proven: 1,
  measured_seconds: null,
  data_age_seconds: 32400,
}

const items = [
  { kind: 'app', name: 'shop', state: 'proven' },
  {
    kind: 'app',
    name: 'worker',
    state: 'not_proven',
    reason_code: 'no_health_check',
  },
]

const blocked = {
  items: [
    {
      kind: 'database',
      name: 'db',
      method: null,
      will_prove: false,
      reason_code: 'no_backup',
      backup_at: null,
      expected_seconds: null,
    },
  ],
  disk_needed_bytes: null,
  can_start: false,
  blocked_reason: 'nothing_to_prove',
}

function serve(history: unknown[], plan: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      let body: object = { items: history }
      if (url.endsWith('/drills/plan')) body = plan
      else if (url.endsWith('/drills/d1')) body = { ...summary, items }
      else if (url.endsWith('/drill-schedule'))
        body = { every: 'off', every_hours: 0, next_due_at: null }
      return Promise.resolve(
        new Response(JSON.stringify(body), { status: 200 }),
      )
    }),
  )
}

const show = () =>
  renderInRouter(
    <RecoveryDrillCard projectId="p1" projectName="Shop" />,
    createTestQueryClient(),
  )

describe('RecoveryDrillCard', () => {
  it('names what was not proven and keeps an unknown time unknown', async () => {
    serve([summary], blocked)
    await show()
    const sentence = await screen.findByText(/Not proven: worker/)
    expect(sentence).toHaveTextContent('no health check')
    expect(sentence).toHaveTextContent('time not known yet')
    expect(sentence).toHaveTextContent('9 hours old')
    expect(sentence).not.toHaveTextContent('%')
  })

  it('disables Start with the reason when nothing can be proven', async () => {
    serve([], blocked)
    await show()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run a recovery drill' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('button', { name: 'Start drill' }),
    ).toBeDisabled()
    expect(await screen.findByText(/Nothing can be proven yet/)).toBeTruthy()
    expect(within(dialog).getByText(/Disk needed: not known yet/)).toBeTruthy()
    expect(
      within(dialog).getByRole('link', { name: 'Set up a backup for db' }),
    ).toBeTruthy()
  })

  it('stays quiet when the project has nothing to prove', async () => {
    serve([], { ...blocked, items: [] })
    await show()
    expect(await screen.findByText(/Nothing to prove yet/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: /recovery drill/ })).toBeNull()
  })
})
