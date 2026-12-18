import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { WallStrip } from './InfraCanvas'

describe('WallStrip', () => {
  it('offers a named exit control when shown', () => {
    const onExit = vi.fn()
    renderWithQueryI18n(<WallStrip nodes={[]} showExit onExit={onExit} />)
    fireEvent.click(screen.getByRole('button', { name: 'Exit wall' }))
    expect(onExit).toHaveBeenCalledTimes(1)
  })

  it('hides the exit control until the wall wakes', () => {
    renderWithQueryI18n(
      <WallStrip nodes={[]} showExit={false} onExit={() => undefined} />,
    )
    expect(screen.queryByRole('button', { name: 'Exit wall' })).toBeNull()
  })
})
