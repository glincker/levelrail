import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { QuotaReachedHint } from './QuotaReachedHint'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

function refusal(message: string) {
  return new ApiError(409, message, { code: 'quota_exceeded' })
}

afterEach(cleanup)

describe('QuotaReachedHint', () => {
  it('links a team refusal to team settings', () => {
    render(
      <QuotaReachedHint error={refusal('team "a" has reached its quota')} />,
    )
    expect(
      screen
        .getByRole('link', { name: 'reached.teamLink' })
        .getAttribute('href'),
    ).toBe('/settings/teams')
  })

  it('links a project refusal to projects', () => {
    render(
      <QuotaReachedHint error={refusal('project "a" has reached its quota')} />,
    )
    expect(
      screen
        .getByRole('link', { name: 'reached.projectLink' })
        .getAttribute('href'),
    ).toBe('/projects')
  })

  it('renders nothing for other errors', () => {
    render(<QuotaReachedHint error={new ApiError(409, 'name taken')} />)
    expect(screen.queryByTestId('quota-reached-hint')).toBeNull()
  })
})
