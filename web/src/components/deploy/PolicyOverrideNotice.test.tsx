import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { PolicyOverrideNotice } from './PolicyOverrideNotice'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

describe('PolicyOverrideNotice', () => {
  it('requires a reason before overriding', async () => {
    const overridePolicy = vi.fn()
    render(
      <PolicyOverrideNotice
        actions={{
          policyBlock: {
            message: 'no latest tag',
            violations: [
              { code: 'policy_latest_tag_forbidden', message: 'latest tag' },
              { code: 'policy_registry_not_allowed', message: 'bad registry' },
            ],
          },
          overridePolicy,
          imagePending: false,
          imageError: null,
        }}
      />,
    )
    expect(screen.getByText(/latest tag/)).toBeVisible()
    expect(screen.getByText(/bad registry/)).toBeVisible()
    await userEvent.click(
      screen.getByRole('button', { name: 'policyOverride.offer' }),
    )
    const confirm = screen.getByRole('button', {
      name: 'policyOverride.confirm',
    })
    expect(confirm).toBeDisabled()
    await userEvent.type(
      screen.getByLabelText('policyOverride.reason'),
      'hotfix',
    )
    await userEvent.click(confirm)
    expect(overridePolicy).toHaveBeenCalledWith('hotfix')
  })
})
