import { render } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT:
    () => (k: string, o?: Record<string, string | number>) =>
      k.replace('previewDetail_', '') +
      Object.values(o ?? {})
        .map((v) => ` ${v}`)
        .join(''),
}))

import { DeployChangeChips } from './DeployChangeChips'

describe('DeployChangeChips', () => {
  it('shows tag, env counts and port, never env names or values', () => {
    const { container } = render(
      <DeployChangeChips
        changes={{
          image: { from: 'repo/app:1.2', to: 'repo/app:1.3' },
          env_added: ['SECRET_A', 'B'],
          env_changed: ['C'],
          ports: { from: '80', to: '8080' },
        }}
      />,
    )
    const text = container.textContent ?? ''
    expect(text).toContain('image 1.2 1.3')
    expect(text).toContain('envAdded 2')
    expect(text).toContain('envChanged 1')
    expect(text).toContain('ports 8080')
    expect(text).not.toContain('SECRET_A')
  })

  it('renders nothing without changes', () => {
    const { container } = render(<DeployChangeChips changes={undefined} />)
    expect(container.textContent).toBe('')
  })
})
