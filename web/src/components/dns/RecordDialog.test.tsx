import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DnsCapabilities, DnsRecordSet } from '../../types/dns'
import { RecordDialog } from './RecordDialog'
import { jsonResponse, renderDns } from './dnsTestUtils'

const caps: DnsCapabilities = {
  proxied: false,
  routing: false,
  health_checks: false,
  apex_cname: true,
}

function renderDialog(record?: DnsRecordSet) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      jsonResponse({ record: { name: 'www', type: 'A' }, issues: [] }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderDns(
    <RecordDialog
      zone="z1"
      zoneName="example.com"
      caps={caps}
      record={record}
      onClose={vi.fn()}
    />,
  )
  return fetchMock
}

describe('RecordDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('submits the preselected A type with the default TTL as is', async () => {
    const fetchMock = renderDialog()
    expect(screen.getByRole('radio', { name: /^A/ })).toHaveAttribute(
      'aria-checked',
      'true',
    )
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'www' },
    })
    fireEvent.change(screen.getByLabelText(/Address 1/), {
      target: { value: '203.0.113.7' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const call = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    const body = JSON.parse(call[1].body as string) as DnsRecordSet
    expect(body.type).toBe('A')
    expect(body.ttl).toBe(300)
    expect(body.values).toEqual(['203.0.113.7'])
  })

  it('keeps the existing type when editing and keeps TTL under Advanced', () => {
    renderDialog({
      name: 'mail',
      type: 'MX',
      ttl: 3600,
      values: ['10 m.x.net'],
    })
    expect(screen.getByRole('combobox', { name: 'Type' })).toHaveTextContent(
      'MX',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Advanced' }))
    expect(screen.getByLabelText('TTL')).toHaveValue('3600')
  })
})
