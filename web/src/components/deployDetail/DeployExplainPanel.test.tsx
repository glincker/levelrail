import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { DeployExplainPanel } from './DeployExplainPanel'

const refetch = vi.fn()

vi.mock('../ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

vi.mock('../../queries/deployExplain', () => ({
  useDeployExplanation: () => ({
    data: undefined,
    isPending: false,
    isError: true,
    error: new Error('explain down'),
    refetch,
  }),
}))

describe('DeployExplainPanel', () => {
  it('shows the load error with retry instead of nothing', async () => {
    render(<DeployExplainPanel deployId="d1" failed />)
    expect(screen.getByText('explain.title')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'routeError.unreachable.retry' }),
    )
    expect(refetch).toHaveBeenCalled()
  })
})
