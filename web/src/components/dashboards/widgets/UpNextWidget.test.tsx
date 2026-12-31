import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { UpNextWidget } from './UpNextWidget'
import { renderWidget } from './testKit'

vi.mock('@/queries/schedules', () => ({
  useScheduleOverview: () => ({
    isLoading: false,
    error: null,
    data: { from: '', to: '', days: 1, items: [], truncated: false },
  }),
}))

describe('UpNextWidget', () => {
  it('says so when nothing is scheduled', () => {
    renderWidget(<UpNextWidget />)
    expect(screen.getByText('Nothing is scheduled.')).toBeInTheDocument()
  })
})
