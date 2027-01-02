import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import type { TeamResource } from '../../queries/teams'
import { TeamPicker } from './TeamPicker'

function makeTeams(count: number): TeamResource[] {
  return Array.from({ length: count }, (_, i) => ({
    id: `t${i}`,
    name: `Squad ${i}`,
    default: false,
    role: 'owner' as const,
    member_count: 1,
    created_at: '2026-01-01T00:00:00Z',
  }))
}

function renderPicker(count: number) {
  render(
    <AllI18n>
      <TeamPicker teams={makeTeams(count)} selectedId="t0" onPick={() => {}} />
    </AllI18n>,
  )
}

describe('TeamPicker', () => {
  it('has no search box for a few teams', () => {
    renderPicker(3)
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument()
  })

  it('narrows a long team list by name', async () => {
    renderPicker(12)
    await userEvent.setup().type(screen.getByRole('searchbox'), 'squad 11')
    expect(screen.getAllByRole('tab')).toHaveLength(1)
  })
})
