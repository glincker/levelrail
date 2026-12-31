import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AddFirewallRuleDialog } from './AddFirewallRuleDialog'

const mutate = vi.fn()
const host = vi.hoisted(() => ({ data: undefined as object | undefined }))

vi.mock('../../queries/exposure', () => ({
  useExposure: () => ({ data: undefined }),
}))
vi.mock('../../queries/hostFirewall', () => ({
  useHostFirewall: () => host,
}))
vi.mock('../../queries/firewallRules', () => ({
  firewallRuleListQueryOptions: () => ({
    queryKey: ['rules'],
    queryFn: () => Promise.resolve([]),
  }),
  useCreateFirewallRule: () => ({ mutate, isPending: false, isError: false }),
}))

function open() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <AddFirewallRuleDialog />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Add rule' }))
  return document.querySelector<HTMLInputElement>('#fw-port')!
}

describe('AddFirewallRuleDialog', () => {
  it('warns and asks before closing a port the server keeps open', () => {
    host.data = {
      installed: true,
      active: true,
      required: [{ port: 2222, protocol: 'tcp' }],
      commands: [],
    }
    fireEvent.change(open(), { target: { value: '2222' } })
    fireEvent.click(screen.getByText('Deny'))
    expect(screen.getByText(/keeps port 2222 open/)).toBeTruthy()
    expect(screen.getByRole('checkbox')).toBeTruthy()
    host.data = undefined
  })

  it('needs a confirmation before a rule can block SSH', () => {
    const port = open()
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
