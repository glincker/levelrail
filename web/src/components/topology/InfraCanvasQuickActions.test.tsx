import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, ...p }: { children: React.ReactNode }) => (
    <a {...p}>{children}</a>
  ),
}))

const can = vi.hoisted(() => vi.fn((a: string) => a === 'deploy'))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can }),
}))

import { InfraCanvasQuickActions } from './InfraCanvasQuickActions'

describe('InfraCanvasQuickActions', () => {
  it('opens the existing logs and overview tabs, no API call', async () => {
    const onOpenTab = vi.fn()
    render(
      <InfraCanvasQuickActions
        node={{ id: 'app:web', kind: 'app', label: 'web' }}
        onOpenTab={onOpenTab}
      />,
    )
    await userEvent.click(screen.getByRole('button', { name: 'quick.logs' }))
    await userEvent.click(screen.getByRole('button', { name: 'quick.scale' }))
    expect(onOpenTab.mock.calls).toEqual([['logs'], ['overview']])
  })
  it('hides both draft actions with write but without deploy', () => {
    can.mockImplementation((a: string) => a === 'write')
    render(
      <InfraCanvasQuickActions
        node={{ id: 'app:web', kind: 'app', label: 'web' }}
        onOpenTab={vi.fn()}
        onQueueAction={vi.fn()}
      />,
    )
    expect(
      screen.queryByRole('button', { name: 'quick.queueRestart' }),
    ).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'quick.queueRedeploy' }),
    ).toBeNull()
    can.mockImplementation((a: string) => a === 'deploy')
  })
  it('queues restart with the deploy ability', async () => {
    const onQueueAction = vi.fn()
    render(
      <InfraCanvasQuickActions
        node={{ id: 'app:web', kind: 'app', label: 'web' }}
        onOpenTab={vi.fn()}
        onQueueAction={onQueueAction}
      />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'quick.queueRestart' }),
    )
    expect(onQueueAction).toHaveBeenCalledWith(
      { id: 'app:web', kind: 'app', label: 'web' },
      'restart',
    )
  })
  it('hides the draft actions where no draft exists', () => {
    render(
      <InfraCanvasQuickActions
        node={{ id: 'app:web', kind: 'app', label: 'web' }}
        onOpenTab={vi.fn()}
      />,
    )
    expect(
      screen.queryByRole('button', { name: 'quick.queueRestart' }),
    ).toBeNull()
  })
  it('renders nothing for a node kind without actions', () => {
    const { container } = render(
      <InfraCanvasQuickActions
        node={{ id: 'v', kind: 'volume', label: 'v' }}
        onOpenTab={vi.fn()}
      />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
