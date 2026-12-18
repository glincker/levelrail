import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasDeployStrip } from './InfraCanvasDeployStrip'
import type { CanvasDeployState } from '../../lib/canvasFlows'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
const canDeploy = vi.hoisted(() => ({ value: true }))
vi.mock('../../hooks/useCanDeploy', () => ({
  useCanDeploy: () => canDeploy.value,
}))

const base: CanvasDeployState = { failed: false, awaitingApproval: false }
const at = { x: 0, y: 0 }

describe('InfraCanvasDeployStrip', () => {
  it('shows pending approval with a link, not a success state', () => {
    renderWithQueryI18n(
      <InfraCanvasDeployStrip
        app="web"
        position={at}
        state={{ ...base, awaitingApproval: true }}
      />,
    )
    expect(screen.getByText('Pending approval')).toBeTruthy()
    expect(
      screen.getByRole('link', { name: 'View approval' }).getAttribute('href'),
    ).toBe('/approvals')
  })

  it('shows failed with last good deploy and a rollback', () => {
    renderWithQueryI18n(
      <InfraCanvasDeployStrip
        app="web"
        position={at}
        state={{
          ...base,
          failed: true,
          rollbackTo: 'd1',
          lastDeployAt: '2026-12-01T10:00:00Z',
        }}
      />,
    )
    expect(screen.getByText('Last deploy failed')).toBeTruthy()
    expect(screen.getByText(/Last good deploy/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Roll back' })).toBeTruthy()
  })

  it('disables rollback with a reason without permission', () => {
    canDeploy.value = false
    renderWithQueryI18n(
      <InfraCanvasDeployStrip
        app="web"
        position={at}
        state={{ ...base, failed: true, rollbackTo: 'd1' }}
      />,
    )
    const btn = screen.getByRole('button', { name: /Roll back/ })
    expect(btn.getAttribute('aria-disabled')).toBe('true')
    expect(btn.getAttribute('title')).toBe(
      'You do not have permission to deploy',
    )
    canDeploy.value = true
  })
})
