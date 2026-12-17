import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { OwnCertUploadDialog } from './OwnCertUploadDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

const report = {
  valid: true,
  report: {
    key_matches: true,
    chain_reordered: true,
    chain_length: 2,
    trusted: true,
    not_after: '2036-01-01T00:00:00Z',
    days_left: 900,
    expired: false,
    sans: ['lab.test', '*.lab.test'],
    errors: null,
    warnings: ['short key'],
  },
  impact: {
    newly_covered: ['app.lab.test'],
    shadowed_by_app_upload: null,
    conflicts: null,
  },
}

describe('OwnCertUploadDialog', () => {
  it('checks first, saves second and keeps the key out of the cache', async () => {
    const sent: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        sent.push(`${init?.method ?? 'GET'} ${url}`)
        const body = url.endsWith('/validate')
          ? report
          : { id: 'c1', name: 'Lab wildcard' }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const client = new QueryClient()
    const onOpenChange = vi.fn()
    render(
      <QueryClientProvider client={client}>
        <AllI18n>
          <OwnCertUploadDialog open target={null} onOpenChange={onOpenChange} />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.change(await screen.findByLabelText('Certificate (PEM)'), {
      target: { value: 'CERT' },
    })
    fireEvent.change(screen.getByLabelText('Private key (PEM)'), {
      target: { value: 'SECRETKEY' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Check certificate' }))
    expect(await screen.findByText('app.lab.test')).toBeTruthy()
    expect(screen.getByText('*.lab.test, lab.test')).toBeTruthy()
    expect(screen.getByText('Repaired into the correct order')).toBeTruthy()
    expect(sent).toEqual(['POST /api/v1/tls/library/validate'])

    fireEvent.click(screen.getByRole('button', { name: 'Save certificate' }))
    await waitFor(() => {
      expect(onOpenChange).toHaveBeenCalledWith(false)
    })
    expect(sent[1]).toBe('POST /api/v1/tls/library')
    expect(
      screen.getByLabelText<HTMLTextAreaElement>('Private key (PEM)').value,
    ).toBe('')
    await waitFor(() => {
      const cached = client
        .getMutationCache()
        .getAll()
        .map((m) => m.state.variables)
      expect(JSON.stringify(cached)).not.toContain('SECRETKEY')
    })
    expect(
      JSON.stringify(
        client
          .getQueryCache()
          .getAll()
          .map((q) => q.state.data),
      ),
    ).not.toContain('SECRETKEY')
  })
})
