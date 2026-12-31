import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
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
})
