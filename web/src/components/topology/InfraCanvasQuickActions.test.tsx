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
