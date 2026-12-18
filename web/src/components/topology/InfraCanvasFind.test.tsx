import { useRef } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { InfraCanvasFind } from './InfraCanvasFind'

const nodes = [
  { id: 'a', label: 'Web', kind: 'app' },
  { id: 'b', label: 'Orders', kind: 'database' },
  { id: 'c', label: 'Worker', kind: 'app' },
]

function Harness({
  onFly,
  onClose,
}: {
  onFly: (id: string) => void
  onClose: () => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  return (
    <div>
      <div ref={ref}>
        {nodes.map((n) => (
          <button key={n.id} type="button" data-node-id={n.id}>
            {n.label}
          </button>
        ))}
      </div>
      <InfraCanvasFind
        nodes={nodes}
        rootRef={ref}
        onFly={onFly}
        onClose={onClose}
      />
    </div>
  )
}

describe('InfraCanvasFind', () => {
  it('marks matches, steps with arrows and flies on Enter', async () => {
    const user = userEvent.setup()
    const onFly = vi.fn()
    const onClose = vi.fn()
    render(<Harness onFly={onFly} onClose={onClose} />)
    await user.type(screen.getByRole('textbox'), 'app')
    expect(screen.getByText('Orders').getAttribute('data-find')).toBe('dim')
    expect(screen.getByText('Web').getAttribute('data-find')).toBe('match')
    await user.keyboard('{ArrowDown}{Enter}')
    expect(onFly).toHaveBeenCalledWith('c')
    expect(onClose).toHaveBeenCalled()
  })

  it('closes on Escape', async () => {
    const user = userEvent.setup()
    const onClose = vi.fn()
    render(<Harness onFly={vi.fn()} onClose={onClose} />)
    await user.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalled()
  })
})
