import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { DnsNamesEditor } from './DnsNamesEditor'
import type { AppDetail } from '../types/appDetail'
import { AllI18n } from '@/test/allI18n'

const mutate = vi.fn()

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false, isError: false }),
}))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: () => null }))

const app = { name: 'web', dns_names: ['api'] } as unknown as AppDetail

describe('DnsNamesEditor', () => {
  it('rejects a bad name inline, then saves the cleared list', async () => {
    const user = userEvent.setup()
    render(<DnsNamesEditor app={app} />, { wrapper: AllI18n })
    await user.click(screen.getByRole('button', { name: 'Add name' }))
    await user.type(screen.getByLabelText('DNS name 2'), '*.bad')
    await user.click(screen.getByRole('button', { name: 'Save names' }))
    expect(screen.getByText(/Use lowercase letters/)).toBeInTheDocument()
    expect(mutate).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: 'Remove name 2' }))
    await user.click(screen.getByRole('button', { name: 'Remove name 1' }))
    await user.click(screen.getByRole('button', { name: 'Save names' }))
    expect(mutate.mock.calls[0]?.[0]).toEqual({ name: 'web', dns_names: [] })
  })
})
