import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { HealthChecksPanel } from './HealthChecksPanel'
import { jsonResponse, renderDns } from './dnsTestUtils'

afterEach(() => vi.unstubAllGlobals())

describe('HealthChecksPanel', () => {
  it('asks before deleting a health check', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        jsonResponse(
          init?.method === 'DELETE'
            ? {}
            : [{ id: 'hc1', type: 'HTTP', fqdn: 'a.example.com' }],
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const deletes = () =>
      fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')
    renderDns(<HealthChecksPanel />)

    fireEvent.click(
      await screen.findByRole('button', { name: 'Delete health check hc1' }),
    )
    expect(deletes()).toHaveLength(0)

    fireEvent.click(screen.getByRole('button', { name: 'Delete health check' }))
    await waitFor(() => expect(deletes()).toHaveLength(1))
  })
})
