import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { CreatedAddressToast } from './CreatedAddressToast'
import { ingressSettingsKeys } from '../queries/domains'
import { createTestQueryClient } from '../test/testQueryClient'
import type { AppDetail } from '../types/appDetail'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

const app = (dns: string) =>
  ({
    name: 'web',
    auto_domain: 'web.example.com',
    dns: { domain: 'web.example.com', dns },
  }) as AppDetail

function show(dns: string, port?: number) {
  const client = createTestQueryClient()
  client.setQueryData(ingressSettingsKeys.all, { public_https_port: port })
  return render(<CreatedAddressToast app={app(dns)} />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

describe('CreatedAddressToast', () => {
  it('links the address and offers a DNS fix only when DNS failed', () => {
    const { rerender } = show('created')
    expect(
      screen.getByRole('link', { name: 'createdAddress.open' }),
    ).toHaveAttribute('href', 'https://web.example.com')
    expect(screen.queryByText('createdAddress.fixDns')).not.toBeInTheDocument()
    rerender(<CreatedAddressToast app={app('error')} />)
    expect(screen.getByText('createdAddress.fixDns')).toBeInTheDocument()
  })

  it('opens on the public HTTPS port', () => {
    show('created', 8443)
    expect(
      screen.getByRole('link', { name: 'createdAddress.open' }),
    ).toHaveAttribute('href', 'https://web.example.com:8443')
  })
})
