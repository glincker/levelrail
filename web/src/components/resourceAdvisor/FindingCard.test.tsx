import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { AdvisorFinding } from '../../types/resourceAdvisor'
import { FindingCard } from './FindingCard'

const finding = {
  id: 'f1',
  kind: 'other',
  severity: 'info',
  title: 'Memory limit is high',
  why: 'Peak use is far below the limit.',
  evidence: { samples: 42 },
  impact: {},
  appliable: false,
  can_apply: false,
} as unknown as AdvisorFinding

describe('FindingCard', () => {
  it('opens the evidence from a button that counts its samples', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(<FindingCard finding={finding} />)
    const trigger = screen.getByRole('button', {
      name: 'Show evidence (42 samples)',
    })
    await user.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
  })

  it('links a memory pressure finding to its server page', async () => {
    await renderInRouter(
      <FindingCard
        finding={{
          ...finding,
          kind: 'host_memory_pressure',
          resource: { kind: 'node', name: 'n1' },
        }}
      />,
    )
    expect(
      screen.getByRole('link', { name: 'Open server page' }),
    ).toHaveAttribute('href', '/nodes/n1')
  })

  it('offers Docker clean up on a disk forecast', () => {
    renderWithQueryI18n(
      <FindingCard finding={{ ...finding, kind: 'disk_forecast' }} />,
    )
    expect(
      screen.getByRole('button', { name: 'Clean up now' }),
    ).toBeInTheDocument()
  })

  const idleDb: AdvisorFinding = {
    ...finding,
    kind: 'idle_database',
    resource: { kind: 'database', name: 'pg' },
    can_sleep: true,
  }

  it('sleeps an idle database only after the confirm', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          init?.method === 'POST' ? '{}' : '{"eligible":true,"blockers":[]}',
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<FindingCard finding={idleDb} />)
    await user.click(screen.getByRole('button', { name: 'Sleep pg' }))
    // Opening the confirm only reads eligibility, nothing sleeps yet.
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ method: 'POST' }),
    )
    const confirm = screen.getByRole('button', { name: 'Sleep' })
    await waitFor(() => expect(confirm).toBeEnabled())
    await user.click(confirm)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/databases/pg/sleep/now',
      expect.objectContaining({ method: 'POST' }),
    )
    vi.unstubAllGlobals()
  })

  it.each([
    ['the caller may not sleep it', { can_sleep: false }],
    ['the finding is another kind', { kind: 'other' }],
  ])('offers no sleep when %s', (_, override) => {
    renderWithQueryI18n(<FindingCard finding={{ ...idleDb, ...override }} />)
    expect(screen.queryByRole('button', { name: /sleep/i })).toBeNull()
  })
})
