import { act, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeploysBelowFold } from './DeploysBelowFold'

vi.mock('../../BuildLimitsCard', () => ({
  BuildLimitsCard: () => <p>limits</p>,
}))
vi.mock('../../deploy/ScheduledDeploysList', () => ({
  ScheduledDeploysList: () => <p>scheduled</p>,
}))

describe('DeploysBelowFold', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('mounts the cards only once scrolled into view', () => {
    let intersect = () => {}
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(cb: (e: { isIntersecting: boolean }[]) => void) {
          intersect = () => cb([{ isIntersecting: true }])
        }
        observe() {}
        disconnect() {}
      },
    )
    render(<DeploysBelowFold appName="web" />)
    expect(screen.queryByText('limits')).toBeNull()
    expect(screen.queryByText('scheduled')).toBeNull()
    act(() => intersect())
    expect(screen.getByText('limits')).toBeInTheDocument()
    expect(screen.getByText('scheduled')).toBeInTheDocument()
  })
})
