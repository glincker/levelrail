import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { SleepSaversCard } from './SleepSaversCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('../../queries/sleepSavers', () => ({
  useSleepSavers: () => ({
    data: {
      top_savers: [
        {
          name: 'a',
          asleep_seconds_7d: 7200,
          wake_count_7d: 3,
          memory_gib_hours_saved_7d: 1.5,
        },
        { name: 'b', asleep_seconds_7d: 3600, wake_count_7d: 0 },
      ],
    },
  }),
}))

describe('SleepSaversCard', () => {
  it('shows a missing saving as unknown, not zero', () => {
    render(
      <AllI18n>
        <SleepSaversCard />
      </AllI18n>,
    )
    const [a, b] = screen.getAllByRole('listitem')
    expect(a?.textContent).toContain('1.5 GiB-hours')
    expect(b?.textContent).toContain('Saving unknown')
    expect(b?.textContent).not.toContain('GiB-hours')
  })
})
