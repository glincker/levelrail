import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { LogLine } from '../hooks/useLogStream'
import { bucketLogLevels } from '../lib/logLevelBuckets'
import { LogLevelStrip } from './LogLevelStrip'

const line = (id: number, text: string): LogLine => ({
  id,
  line: text,
  stream: 'stdout',
})

describe('LogLevelStrip', () => {
  afterEach(cleanup)

  it('counts each bucket and targets the first error over a warning', () => {
    const buckets = bucketLogLevels(
      [line(0, 'warn: a'), line(1, 'error: b'), line(2, 'ok'), line(3, 'ok')],
      2,
    )
    expect(buckets[0]).toMatchObject({ errors: 1, warnings: 1, targetId: 1 })
    expect(buckets[1]?.targetId).toBeNull()
  })

  it('jumps to the line of the clicked bar and moves with arrows', () => {
    const onJump = vi.fn()
    render(
      <LogLevelStrip
        lines={[line(7, 'error: x'), line(8, 'ok'), line(9, 'warn: y')]}
        onJump={onJump}
      />,
    )
    const bars = screen.getAllByRole('button')
    expect(bars).toHaveLength(2)
    fireEvent.keyDown(bars[0] as HTMLElement, { key: 'ArrowRight' })
    expect(document.activeElement).toBe(bars[1])
    fireEvent.click(bars[1] as HTMLElement)
    expect(onJump).toHaveBeenCalledWith(9)
  })

  it('renders nothing without errors or warnings', () => {
    const { container } = render(
      <LogLevelStrip lines={[line(0, 'ok')]} onJump={vi.fn()} />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
