import '../../test/allI18n'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Deployment } from '../../types/deployment'
import { ConfirmActionDialog } from './ConfirmActionDialog'

const panel = vi.fn()
vi.mock('../RollbackImpactPanel', () => ({
  RollbackImpactPanel: (props: { appName: string; targetDeployId: string }) => {
    panel(props)
    return <p>impact</p>
  },
}))

const deployment = {
  id: 'dep-1',
  app: 'shop',
  image: 'shop:1',
  image_ref: '',
  image_digest: 'sha256:abc',
  environment: 'production',
} as Deployment

describe('ConfirmActionDialog', () => {
  it('shows what a rollback changes', () => {
    render(
      <ConfirmActionDialog
        action={{ kind: 'rollback', deployment }}
        busy={false}
        onConfirm={() => {}}
        onDismiss={() => {}}
      />,
    )
    expect(screen.getByText('impact')).toBeInTheDocument()
    expect(panel).toHaveBeenCalledWith(
      expect.objectContaining({ appName: 'shop', targetDeployId: 'dep-1' }),
    )
  })

  it('has no comparison for a redeploy', () => {
    render(
      <ConfirmActionDialog
        action={{ kind: 'redeploy', deployment }}
        busy={false}
        onConfirm={() => {}}
        onDismiss={() => {}}
      />,
    )
    expect(screen.queryByText('impact')).not.toBeInTheDocument()
  })
})
