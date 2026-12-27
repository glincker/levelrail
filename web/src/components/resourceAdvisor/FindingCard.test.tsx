import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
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
})
