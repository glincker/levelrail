import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { SidebarProvider, useSidebar } from './sidebar'

function Probe() {
  const { state, isTablet, toggleSidebar } = useSidebar()
  return (
    <button type="button" onClick={toggleSidebar}>
      {`${isTablet ? 'tablet' : 'desktop'}:${state}`}
    </button>
  )
}

describe('sidebar tablet mode', () => {
  beforeAll(() => {
    window.innerWidth = 1024
    window.matchMedia = ((q: string) => ({
      matches: false,
      media: q,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    })) as unknown as typeof window.matchMedia
  })
  afterEach(() => localStorage.clear())

  it('starts as a rail even when the saved desktop choice is open', () => {
    localStorage.setItem('sidebar_state', 'true')
    render(
      <SidebarProvider>
        <Probe />
      </SidebarProvider>,
    )
    expect(screen.getByRole('button').textContent).toBe('tablet:collapsed')
  })

  it('expands as an overlay and leaves the saved desktop choice alone', () => {
    localStorage.setItem('sidebar_state', 'true')
    render(
      <SidebarProvider>
        <Probe />
      </SidebarProvider>,
    )
    fireEvent.click(screen.getByRole('button'))
    expect(screen.getByRole('button').textContent).toBe('tablet:expanded')
    expect(localStorage.getItem('sidebar_state')).toBe('true')
    fireEvent.click(screen.getByRole('button'))
    expect(screen.getByRole('button').textContent).toBe('tablet:collapsed')
    expect(localStorage.getItem('sidebar_state')).toBe('true')
  })
})
