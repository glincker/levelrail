import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { TlsReportCard } from './TlsReportCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TlsReportCard', () => {
  it('probes only on request and shows the fix', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            policy_min: '1.2',
            skipped: 0,
            checked_at: '2026-12-30T00:00:00Z',
            domains: [
              {
                domain: 'a.example.com',
                app: 'web',
                status: 'fail',
                versions: ['TLS 1.3'],
                chain: ['leaf'],
                days_left: 2,
                issues: [{ code: 'expires_soon', severity: 'fail', fix: 'x' }],
              },
            ],
          }),
          { status: 200 },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <TlsReportCard onOpenHost={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Check all domains' }))
    expect(await screen.findByText('a.example.com')).toBeTruthy()
    expect(screen.getByText(/Check that renewal works/)).toBeTruthy()
  })
})
