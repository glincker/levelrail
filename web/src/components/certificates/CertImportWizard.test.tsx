import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertImportWizard } from './CertImportWizard'
import { A_KEY, A_PEM, I_PEM } from './certImportFixtures'

describe('CertImportWizard', () => {
  it('shows a proposal and imports only the paired certificate', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        return Promise.resolve(
          new Response(JSON.stringify({ id: 'c1', name: 'a' })),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <CertImportWizard open onOpenChange={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    const file = (name: string, body: string) => new File([body], name)
    fireEvent.change(screen.getByLabelText('Choose files'), {
      target: { files: [file('a.pem', A_PEM + I_PEM), file('a.key', A_KEY)] },
    })
    expect(await screen.findByLabelText('Name for a.lab.test')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Import 1' }))
    await waitFor(() => {
      expect(screen.getByText('1 imported, 0 failed')).toBeTruthy()
    })
    expect(
      calls.some((c) => c.startsWith('POST') && c.endsWith('/library')),
    ).toBe(true)
    vi.unstubAllGlobals()
  })
})
