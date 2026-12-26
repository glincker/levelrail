import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { AddFirewallRuleDialog } from './AddFirewallRuleDialog'

const mutate = vi.fn()

vi.mock('../../queries/exposure', () => ({
  useExposure: () => ({ data: undefined }),
}))
vi.mock('../../queries/hostFirewall', () => ({
  useHostFirewall: () => ({ data: undefined }),
}))
vi.mock('../../queries/firewallRules', () => ({
  useCreateFirewallRule: () => ({ mutate, isPending: false, isError: false }),
}))

describe('AddFirewallRuleDialog', () => {
  it('needs a confirmation before a rule can block SSH', () => {
    render(
      <AllI18n>
        <AddFirewallRuleDialog />
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Add rule' }))
    const port = document.querySelector<HTMLInputElement>('#fw-port')!
    fireEvent.change(port, { target: { value: '22' } })
    expect(screen.queryByRole('checkbox')).toBeNull()

    fireEvent.click(screen.getByText('Deny'))
    const submit = document.querySelector<HTMLButtonElement>(
      'button[type="submit"]',
    )!
    expect(submit.disabled).toBe(true)

    fireEvent.click(screen.getByRole('checkbox'))
    expect(submit.disabled).toBe(false)
    fireEvent.click(submit)
    expect(mutate).toHaveBeenCalledTimes(1)
  })
})
