import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { cloudflareDnsKeys } from '@/queries/cloudflareDns'
import { cloudflareAccountsKey } from '@/queries/cloudflareAccounts'
import { grantsMeKey } from '@/queries/cloudflareGrants'
import { DnsConnectPopover } from './DnsConnectPopover'

describe('DnsConnectPopover', () => {
  it('asks before replacing a stored token', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch')
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity } },
    })
    client.setQueryData(cloudflareDnsKeys.all, {
      enabled: true,
      has_token: true,
    })
    client.setQueryData(grantsMeKey, { root: false })
    render(
      <QueryClientProvider client={client}>
        <DnsConnectPopover provider="cloudflare" label="Cloudflare">
          open
        </DnsConnectPopover>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'open' }))
    fireEvent.change(await screen.findByLabelText('connect.tokenLabel'), {
      target: { value: 'placeholder' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'connect.replace' }))
    expect(await screen.findByText('connect.replaceTitle')).toBeInTheDocument()
    expect(fetchSpy).not.toHaveBeenCalled()
    fetchSpy.mockRestore()
  })

  it('offers root another account instead of replacing', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity } },
    })
    client.setQueryData(cloudflareDnsKeys.all, {
      enabled: true,
      has_token: false,
    })
    client.setQueryData(grantsMeKey, { root: true })
    client.setQueryData(cloudflareAccountsKey, {
      accounts: [{ id: 'primary', name: 'Home', primary: true, zones: [] }],
    })
    render(
      <QueryClientProvider client={client}>
        <DnsConnectPopover provider="cloudflare" label="Cloudflare">
          open
        </DnsConnectPopover>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'open' }))
    expect(
      await screen.findByRole('button', { name: 'connect.addAccount' }),
    ).toBeInTheDocument()
    expect(screen.queryByText('connect.replaceWarning')).not.toBeInTheDocument()
  })
})
