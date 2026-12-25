import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { runSharedEnvApply } from '../../lib/sharedEnvApply'
import { SharedEnvApplyPanel } from './SharedEnvApplyPanel'

vi.mock('../../lib/sharedEnvApply', async (original) => ({
  ...(await original<typeof import('../../lib/sharedEnvApply')>()),
  runSharedEnvApply: vi.fn(),
}))

const run = vi.mocked(runSharedEnvApply)

describe('SharedEnvApplyPanel', () => {
  beforeEach(() => {
    run.mockReset()
  })

  it('renders nothing when no app uses the change', () => {
    const { container } = render(
      <SharedEnvApplyPanel
        offer={{ apps: [], hidden: 0, buildKeys: [] }}
        onFinished={vi.fn()}
      />,
    )
    expect(container).toBeEmptyDOMElement()
  })

  it('shows hidden apps without a restart button', () => {
    render(
      <SharedEnvApplyPanel
        offer={{ apps: [], hidden: 2, buildKeys: [] }}
        onFinished={vi.fn()}
      />,
    )
    expect(screen.getByText('sharedApply.hidden')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('runs the apps and reports what is left', async () => {
    run.mockImplementation((_apps, onChange) => {
      const results = [
        { app: 'api', state: 'healthy' as const },
        { app: 'web', state: 'failed' as const, reason: 'timeout' as const },
      ]
      onChange(results)
      return Promise.resolve(results)
    })
    const onFinished = vi.fn()
    render(
      <SharedEnvApplyPanel
        offer={{ apps: ['api', 'web'], hidden: 0, buildKeys: [] }}
        onFinished={onFinished}
      />,
    )
    fireEvent.click(screen.getByText('sharedApply.restart'))
    expect(await screen.findByText('sharedApply.retry')).toBeInTheDocument()
    expect(onFinished).toHaveBeenCalledWith(['web'])
  })
})
