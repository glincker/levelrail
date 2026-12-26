import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LastChange } from './LastChange'
import type { DeployAttempt } from '../../types/deployAttempt'

vi.mock('../../queries/deployEvents', () => ({
  useDeployTimeline: () => ({ data: undefined }),
}))

afterEach(() => {
  vi.restoreAllMocks()
})

describe('app overview last change', () => {
  it('reveals a clipped commit message on hover', async () => {
    vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(200)
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100)
    const message = 'fix: keep the upload limit when the proxy restarts'
    const latest = { id: 'd1', commit_message: message } as DeployAttempt
    const { container } = render(
      <LastChange appName="shop" latest={latest} fix={null} />,
    )
    fireEvent.mouseEnter(container.querySelector('p') as HTMLElement)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(message)
  })
})
