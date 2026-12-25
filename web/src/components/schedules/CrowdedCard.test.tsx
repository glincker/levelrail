import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import CrowdedCard from './CrowdedCard'

const useSchedulePressure = vi.fn()
vi.mock('@/queries/scheduleSpread', () => ({
  useSchedulePressure: () => useSchedulePressure() as unknown,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

describe('CrowdedCard', () => {
  it('stays hidden until schedules start together', () => {
    useSchedulePressure.mockReturnValue({ data: { spots: [], hours: [] } })
    const { container } = render(<CrowdedCard />)
    expect(container.innerHTML).toBe('')
  })

  it('offers to spread a crowded minute', () => {
    useSchedulePressure.mockReturnValue({
      data: {
        timezone: 'UTC',
        hidden: 0,
        hours: [0, 3],
        spots: [{ time: '01:00', count: 3, ids: ['task:a/1'] }],
      },
    })
    render(<CrowdedCard />)
    expect(screen.getByRole('button', { name: 'spread' })).toBeTruthy()
  })
})
