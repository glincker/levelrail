import { fireEvent, screen, waitFor } from '@testing-library/react'
import { useQueryClient } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { PageDomains } from './PageDomains'
import { renderWithQuery } from '../../test/renderWithQuery'
import type { AppDetail } from '../../types/appDetail'

const h = vi.hoisted(() => ({
  connected: false,
  add: vi.fn(),
  detect: vi.fn(),
  remove: vi.fn(),
}))

vi.mock('react-i18next', async (orig) => ({
  ...(await orig<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/pagesSites', async (orig) => ({
  ...(await orig<typeof import('../../queries/pagesSites')>()),
  addSiteDomain: h.add,
  removeSiteDomain: h.remove,
}))
vi.mock('../../queries/domainDns', () => ({ detectDnsProvider: h.detect }))
vi.mock('../../queries/certificates', () => ({
  useCertificates: () => ({ data: [] }),
}))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('../overview/useAppUrl', () => ({
  useDomainUrl: () => (d: string) => d,
}))
vi.mock('../dns/DomainDnsFix', () => ({ DomainDnsFix: () => null }))
vi.mock('../dns/DnsConnectPopover', () => ({
  DnsConnectPopover: ({ children }: { children: ReactNode }) => {
    const qc = useQueryClient()
    return (
      <button
        type="button"
        onClick={() => {
          h.connected = true
          void qc.invalidateQueries({ queryKey: ['dns-setup'] })
        }}
      >
        {children}
      </button>
    )
  },
}))

const setup = (mode: 'auto' | 'manual') => ({
  domain: 'www.example.com',
  mode,
  records: [{ type: 'A', name: 'www.example.com', value: '203.0.113.7' }],
  verified: false,
  cert: 'pending',
})

describe('PageDomains', () => {
  beforeEach(() => {
    h.connected = false
    h.add.mockReset()
    h.detect.mockImplementation(() =>
      Promise.resolve({ provider: 'cloudflare', connected: h.connected }),
    )
  })

  it('connects the DNS account in place, then adds the record', async () => {
    h.add
      .mockResolvedValueOnce(setup('manual'))
      .mockResolvedValueOnce(setup('auto'))
    renderWithQuery(
      <PageDomains app={{ name: 's', domains: [] } as unknown as AppDetail} />,
    )
    fireEvent.change(screen.getByLabelText('domains.label'), {
      target: { value: 'www.example.com' },
    })
    const input = screen.getByLabelText('domains.label')
    fireEvent.submit(input.closest('form') as HTMLFormElement)
    const connect = await screen.findByRole('button', { name: 'connectAction' })
    expect(screen.getByRole('table')).toBeTruthy()
    fireEvent.click(connect)
    await waitFor(() => expect(h.add).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.queryByRole('table')).toBeNull())
  })

  it('removes a domain only after confirming', async () => {
    h.remove.mockResolvedValue([])
    renderWithQuery(
      <PageDomains
        app={{ name: 's', domains: ['a.test'] } as unknown as AppDetail}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'domains.remove' }))
    expect(h.remove).not.toHaveBeenCalled()
    fireEvent.click(
      await screen.findByRole('button', { name: 'domains.removeConfirm' }),
    )
    await waitFor(() => expect(h.remove).toHaveBeenCalledWith('s', 'a.test'))
  })
})
