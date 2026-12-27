import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { ScanPolicyCard } from './ScanPolicyCard'

const refetch = vi.fn()
let error: Error

vi.mock('../ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/projectScanPolicy', () => ({
  useProjectScanPolicy: () => ({
    data: undefined,
    isError: true,
    error,
    refetch,
  }),
  useSaveProjectScanPolicy: () => ({ error: null, isPending: false }),
}))

describe('ScanPolicyCard', () => {
  beforeEach(() => {
    error = new ApiError(500, 'boom')
  })

  it('shows the load error with retry instead of nothing', async () => {
    render(<ScanPolicyCard projectId="p1" />)
    expect(screen.getByText('project.title')).toBeTruthy()
    await userEvent.click(
      screen.getByRole('button', { name: 'routeError.unreachable.retry' }),
    )
    expect(refetch).toHaveBeenCalled()
  })

  it('stays hidden when supply chain visibility is off (501)', () => {
    error = new ApiError(501, 'not implemented')
    const { container } = render(<ScanPolicyCard projectId="p1" />)
    expect(container.firstChild).toBeNull()
  })
})
