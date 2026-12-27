import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18n from '../i18n'
import { IngressDomainCheck } from './IngressSettingsCard'

await i18n.loadNamespaces(['ingressSettings', 'domains'])

const refetch = vi.fn()
vi.mock('../queries/domains', () => ({
  useUpdateIngressSettings: () => ({ mutate: vi.fn(), isPending: false }),
  useIngressDomainCheck: () => ({
    isFetching: false,
    refetch,
    data: {
      configured: true,
      status: 'connected',
      expected_host: '203.0.113.7',
      host_inferred: false,
    },
  }),
}))
vi.mock('./DomainDnsCheck', () => ({
  DomainCheckPanel: () => <div>panel</div>,
}))

describe('IngressDomainCheck', () => {
  it('shows the result with a re-check button', () => {
    render(<IngressDomainCheck domain="example.com" />)
    expect(screen.getByText('203.0.113.7')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Check again' }))
    expect(refetch).toHaveBeenCalled()
  })
})
