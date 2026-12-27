import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/apiError'
import { RegistryVendorGrid } from './RegistryVendorGrid'

const refetch = vi.fn()
let error: Error
vi.mock('../../queries/registryVendors', () => ({
  useRegistryVendors: () => ({ isError: true, error, refetch }),
}))
vi.mock('./RegistryVendorForm', () => ({ RegistryVendorForm: () => null }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

describe('RegistryVendorGrid load failure', () => {
  afterEach(cleanup)

  it('shows a retry instead of vanishing', async () => {
    error = new ApiError(500, 'boom')
    render(<RegistryVendorGrid />)
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('stays hidden on %i', (status) => {
    error = new ApiError(status, 'no')
    const { container } = render(<RegistryVendorGrid />)
    expect(container).toBeEmptyDOMElement()
  })
})
