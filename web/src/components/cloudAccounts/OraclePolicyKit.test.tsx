import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { OraclePolicyKit } from './OraclePolicyKit'

const mutate = vi.fn()
vi.mock('../../queries/oraclePolicyKit', () => ({
  useOraclePolicyKit: () => ({
    mutate,
    isPending: false,
    isError: false,
    error: null,
  }),
}))

describe('OraclePolicyKit', () => {
  it('asks for the text only once both names are given', async () => {
    render(<OraclePolicyKit />)
    const show = screen.getByRole('button', { name: 'oraclePolicy.show' })
    expect(show).toBeDisabled()
    await userEvent.type(screen.getByLabelText('oraclePolicy.group'), 'ops')
    await userEvent.type(
      screen.getByLabelText('oraclePolicy.compartment'),
      'apps',
    )
    await userEvent.click(show)
    expect(mutate).toHaveBeenCalledWith({
      group_name: 'ops',
      compartment: 'apps',
      manage: false,
    })
  })
})
