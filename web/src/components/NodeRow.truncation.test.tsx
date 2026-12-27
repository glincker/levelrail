import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { NodeMemoryCell } from './NodeUtilizationCells'
import type { NodeResourceUsage } from '../types/fleetResourceUsage'

describe('server list usage on narrow screens', () => {
  it('wraps used and total memory instead of clipping them', () => {
    const usage = {
      memory_usage_bytes: 1_500_000_000,
      memory_total_bytes: 8_000_000_000,
    } as NodeResourceUsage
    render(<NodeMemoryCell usage={usage} />)
    expect(screen.getByText(/\//)).not.toHaveClass('truncate')
  })
})
