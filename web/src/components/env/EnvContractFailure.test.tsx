import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { EnvContractFailure } from './EnvContractFailure'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'testbin' }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

describe('EnvContractFailure', () => {
  it('shows the CLI line with copy, without opening anything', () => {
    const { container } = render(
      <EnvContractFailure
        appName="web"
        code="env_contract_blocked"
        message="PORT (missing: required key is not set)"
      />,
    )
    expect(container.querySelector('details')).toBeNull()
    expect(
      screen.getByRole('group', { name: 'cli.summary' }),
    ).toHaveTextContent('apps env contract check web')
    expect(screen.getByRole('button', { name: /copy/i })).toBeTruthy()
  })
})
