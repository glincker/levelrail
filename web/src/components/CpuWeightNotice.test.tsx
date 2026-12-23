import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import '../i18n'
import { CpuWeightNotice } from './CpuWeightNotice'

describe('CpuWeightNotice', () => {
  it('warns only when the limit is applied as a weight', async () => {
    const condition = {
      Type: 'CPULimit',
      Status: 'True',
      Reason: 'CPUSharesOnly',
      Message: '',
      LastTransitionTime: '',
    } as const
    const { rerender } = render(<CpuWeightNotice conditions={[]} />)
    expect(screen.queryByRole('alert')).toBeNull()
    rerender(<CpuWeightNotice conditions={[condition]} />)
    expect((await screen.findByRole('alert')).textContent).toMatch(
      /not a hard cap/,
    )
    rerender(
      <CpuWeightNotice
        conditions={[{ ...condition, Reason: 'CPULimitNotEnforced' }]}
      />,
    )
    expect((await screen.findByRole('alert')).textContent).toMatch(
      /not enforced/,
    )
  })
})
