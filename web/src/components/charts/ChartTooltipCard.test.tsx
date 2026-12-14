import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ChartTooltipCard } from './ChartTooltipCard'

describe('ChartTooltipCard', () => {
  it('shows the title and a row per series without colons', () => {
    const { container } = render(
      <ChartTooltipCard
        title="Dec 8, 2026"
        rows={[
          { key: 'a', name: 'Requests', color: 'red', value: '12' },
          { key: 'b', name: 'Cached requests', color: 'blue', value: '0' },
        ]}
      />,
    )
    expect(screen.getByText('Dec 8, 2026')).toBeTruthy()
    expect(screen.getByText('Cached requests')).toBeTruthy()
    expect(screen.getByText('12')).toBeTruthy()
    expect(container.textContent).not.toContain(':')
  })
})
