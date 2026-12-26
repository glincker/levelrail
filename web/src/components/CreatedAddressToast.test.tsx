import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { CreatedAddressToast } from './CreatedAddressToast'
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

describe('CreatedAddressToast', () => {
  it('links the address and offers a DNS fix only when DNS failed', () => {
    const { rerender } = render(<CreatedAddressToast app={app('created')} />)
    expect(
      screen.getByRole('link', { name: 'createdAddress.open' }),
    ).toHaveAttribute('href', 'https://web.example.com')
    expect(screen.queryByText('createdAddress.fixDns')).not.toBeInTheDocument()
    rerender(<CreatedAddressToast app={app('error')} />)
    expect(screen.getByText('createdAddress.fixDns')).toBeInTheDocument()
  })
})
