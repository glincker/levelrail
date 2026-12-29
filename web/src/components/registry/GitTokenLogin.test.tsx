import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { GitTokenLogin } from './GitTokenLogin'
import { AllI18n } from '@/test/allI18n'

const sources = vi.hoisted(() => ({ candidates: [] as unknown[] }))

vi.mock('../../queries/registryCredentials', () => ({
  useRegistryGitSources: () => ({ data: sources }),
}))

describe('GitTokenLogin', () => {
  it('renders nothing without a connected account', () => {
    sources.candidates = []
    const { container } = render(
      <GitTokenLogin
        host="ghcr.io"
        brand="github"
        pending={false}
        onUse={vi.fn()}
      />,
    )
    expect(container).toBeEmptyDOMElement()
  })

  it('passes the chosen connection id', () => {
    sources.candidates = [
      { ref: 'gc_1', label: 'work', owner_label: 'octocat' },
    ]
    const onUse = vi.fn()
    render(
      <AllI18n>
        <GitTokenLogin
          host="ghcr.io"
          brand="github"
          pending={false}
          onUse={onUse}
        />
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: /octocat/ }))
    expect(onUse).toHaveBeenCalledWith('gc_1')
  })
})
