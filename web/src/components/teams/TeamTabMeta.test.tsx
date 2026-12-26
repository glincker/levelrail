import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { TeamTabMeta } from './TeamTabMeta'
import '@/test/allI18n'

describe('TeamTabMeta', () => {
  it('shows how many people are in the team', () => {
    render(
      <TeamTabMeta
        team={{
          id: 't1',
          name: 'ops',
          default: false,
          role: 'owner',
          member_count: 3,
          created_at: '2026-01-01T00:00:00Z',
        }}
      />,
    )
    expect(screen.getByText('3 members')).toBeInTheDocument()
  })
})
