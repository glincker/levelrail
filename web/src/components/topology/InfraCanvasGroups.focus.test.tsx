import { useState } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { GroupFrame } from '../../lib/infraCanvasLayout'
import { InfraCanvasGroups } from './InfraCanvasGroups'

const rect = { x: 0, y: 0, width: 300, height: 200 }
const frame = (collapsed: boolean): GroupFrame => ({
  id: 'g1',
  name: 'Web tier',
  count: 2,
  collapsed,
  health: 'healthy',
  rect,
})

function Harness() {
  const [collapsed, setCollapsed] = useState(false)
  return (
    <InfraCanvasGroups
      frames={[frame(collapsed)]}
      scale={1}
      onToggle={() => setCollapsed((c) => !c)}
    />
  )
}

describe('InfraCanvasGroups focus', () => {
  it('keeps focus on the same group after a keyboard toggle', async () => {
    const user = userEvent.setup()
    render(<Harness />)
    const open = screen.getByRole('button', { expanded: true })
    open.focus()
    await user.keyboard('{Enter}')
    const shut = screen.getByRole('button', { expanded: false })
    expect(document.activeElement).toBe(shut)
    await user.keyboard('{Enter}')
    expect(document.activeElement).toBe(
      screen.getByRole('button', { expanded: true }),
    )
  })
})
