import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import DeployRetry from './DeployRetry'

const h: { source: unknown; mutate: ReturnType<typeof vi.fn> } = vi.hoisted(
  () => ({ source: null, mutate: vi.fn() }),
)

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/gitSources', () => ({
  useGitSource: () => ({ data: h.source, isPending: false }),
}))
vi.mock('../../queries/gitSourceConnect', () => ({
  useDeployGitSource: () => ({ mutate: h.mutate, isPending: false }),
}))

describe('DeployRetry', () => {
  it('rebuilds a git site and republishes an upload site', () => {
    const onPublish = vi.fn()
    const { rerender } = render(
      <DeployRetry name="docs" onPublish={onPublish} />,
    )
    fireEvent.click(screen.getByText('recent.publishAgain'))
    expect(onPublish).toHaveBeenCalledOnce()

    h.source = { branch: 'main' }
    rerender(<DeployRetry name="docs" onPublish={onPublish} />)
    fireEvent.click(screen.getByText('recent.deployAgain'))
    expect(h.mutate).toHaveBeenCalledOnce()
  })
})
