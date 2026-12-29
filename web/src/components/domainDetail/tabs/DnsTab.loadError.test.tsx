import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { DomainDetail } from '../../../types/domainDetail'
import DnsTab from './DnsTab'

const detail = {
  apex: 'example.com',
  cloudflare: { zone_id: 'z1', zone: 'example.com' },
  dns: { records: [] },
} as unknown as DomainDetail

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('DnsTab load error', () => {
  it('offers a retry when the load fails', async () => {
    stubStatus(500)
    renderWithQueryI18n(<DnsTab d={detail} />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
