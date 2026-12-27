import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import '../i18n'
import { CapacityFitHint } from './CapacityFitHint'

vi.mock('../queries/nodes', () => ({
  useNodeListOptional: () => ({
    data: [{ id: 'n1', name: 'box', is_local: true }],
  }),
}))
vi.mock('../queries/nodeCapacity', () => ({
  useNodeCapacity: () => ({
    data: {
      has_reading: true,
      status: { metrics: [{ name: 'memory', total: 1024 * 1_048_576 }] },
    },
  }),
}))
vi.mock('../queries/usageSummary', () => ({
  useUsageSummary: () => ({ data: { local_cpu_cores: 2 } }),
}))

describe('CapacityFitHint', () => {
  it('offers the maximum when the limit is too big, else stays quiet', async () => {
    const onUseMax = vi.fn()
    const { rerender } = render(
      <CapacityFitHint dimension="memory" value="4096" onUseMax={onUseMax} />,
    )
    await userEvent.click(screen.getByRole('button'))
    expect(onUseMax).toHaveBeenCalledWith('1024')
    rerender(<CapacityFitHint dimension="cpu" value="1" onUseMax={onUseMax} />)
    expect(screen.queryByRole('button')).toBeNull()
  })
})
