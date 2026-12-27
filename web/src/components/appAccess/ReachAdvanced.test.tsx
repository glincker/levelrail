import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18n from '../../i18n'
import { ReachAdvanced } from './ReachAdvanced'

await i18n.loadNamespaces(['appAccess'])

describe('ReachAdvanced', () => {
  it('says how many addresses a button reveals', () => {
    render(
      <ReachAdvanced defaultOpen={false}>
        <li>one</li>
        <li>two</li>
      </ReachAdvanced>,
    )
    expect(screen.queryByText('one')).toBeNull()
    fireEvent.click(
      screen.getByRole('button', { name: 'Advanced addresses (2)' }),
    )
    expect(screen.getByText('one')).toBeTruthy()
  })
})
