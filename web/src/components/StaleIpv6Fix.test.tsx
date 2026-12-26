import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { StaleIpv6Fix } from './DomainDnsCheck'
import '@/test/allI18n'

describe('StaleIpv6Fix', () => {
  it('names the record to delete and rechecks', async () => {
    const onRefetch = vi.fn()
    render(
      <StaleIpv6Fix
        domain="shop.example.com"
        addresses={['2001:db8:9::1']}
        isFetching={false}
        onRefetch={onRefetch}
      />,
    )
    expect(screen.getByText('2001:db8:9::1')).toBeInTheDocument()
    expect(screen.getByText('AAAA')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /again/i }))
    expect(onRefetch).toHaveBeenCalled()
  })
})
