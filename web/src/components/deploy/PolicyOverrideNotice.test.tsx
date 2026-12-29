import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { PolicyOverrideNotice } from './PolicyOverrideNotice'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

vi.mock('./RehearseNow', () => ({
  RehearseNow: ({ appName }: { appName: string }) => (
    <button type="button">rehearse {appName}</button>
  ),
}))

describe('PolicyOverrideNotice', () => {
  it('offers a rehearsal when the refusal asks for one', async () => {
    render(
      <PolicyOverrideNotice
        actions={{
          appName: 'web',
          policyBlock: {
            message: 'no rehearsal',
            violations: [
              { code: 'policy_rehearsal_required', message: 'not rehearsed' },
            ],
          },
          overridePolicy: vi.fn(),
          imagePending: false,
          imageError: null,
        }}
      />,
    )
    expect(
      await screen.findByRole('button', { name: 'rehearse web' }),
    ).toBeVisible()
  })

  it('requires a reason before overriding', async () => {
    const overridePolicy = vi.fn()
    render(
      <PolicyOverrideNotice
        actions={{
          appName: 'web',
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
