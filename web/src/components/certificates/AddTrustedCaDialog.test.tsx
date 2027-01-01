import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { AddTrustedCaDialog } from './AddTrustedCaDialog'
import { unreadableFile } from '../../test/badFiles'

afterEach(() => {
  vi.unstubAllGlobals()
})

const anchor = {
  id: 'ta_1',
  name: 'Lab root',
  fingerprint: 'ab12',
  subject: 'CN=Lab root',
  not_after: '2036-01-01T00:00:00Z',
  created_at: '2026-01-01T00:00:00Z',
  created_by: 'admin',
  pem: '',
}

describe('AddTrustedCaDialog', () => {
  it('checks with a dry run before saving', async () => {
    const sent: boolean[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const body = JSON.parse(init?.body as string) as { dry_run: boolean }
        sent.push(body.dry_run)
        return Promise.resolve(
          new Response(
            JSON.stringify({
              anchor,
              dry_run: body.dry_run,
              warnings: ['this CA can sign any name'],
            }),
            {
              status: body.dry_run ? 200 : 201,
            },
          ),
        )
      }),
    )
    const onOpenChange = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <AddTrustedCaDialog open onOpenChange={onOpenChange} />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.change(await screen.findByLabelText('Certificate (PEM)'), {
      target: { value: '-----BEGIN CERTIFICATE-----' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Check certificate' }))
    expect(await screen.findByText('CN=Lab root')).toBeTruthy()
    expect(screen.getByText('this CA can sign any name')).toBeTruthy()
    expect(sent).toEqual([true])
    fireEvent.click(screen.getByRole('button', { name: 'Trust this CA' }))
    await waitFor(() => {
      expect(onOpenChange).toHaveBeenCalledWith(false)
    })
    expect(sent).toEqual([true, false])
  })

  it('says when a picked file cannot be read', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <AddTrustedCaDialog open onOpenChange={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await screen.findByLabelText('Certificate (PEM)')
    fireEvent.change(
      document.querySelector('input[type="file"]') as HTMLInputElement,
      { target: { files: [unreadableFile('ca.pem')] } },
    )
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'ca.pem could not be read.',
    )
  })
})
