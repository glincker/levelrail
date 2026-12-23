import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ChartSkeleton } from './chart-skeleton'

describe('ChartSkeleton', () => {
  it('reserves the given height and marks itself busy', () => {
    render(<ChartSkeleton height="h-40" />)
    const el = screen.getByRole('status')
    expect(el).toHaveAttribute('aria-busy', 'true')
    expect(el).toHaveClass('h-40')
  })
})
