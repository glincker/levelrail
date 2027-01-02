import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertImportWizard } from './CertImportWizard'
import { makeFixtures } from './certImportFixtures.test-helpers'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

const f = makeFixtures()

describe('CertImportWizard', () => {
  it('names the files it could not read and stays on the picker', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <CertImportWizard open onOpenChange={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.change(screen.getByLabelText('Choose files'), {
      target: {
        files: [oversizedFile('big.pem'), unreadableFile('gone.key')],
      },
    })
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('big.pem is too large to read here.')
    expect(alert).toHaveTextContent('gone.key could not be read.')
    expect(screen.getByLabelText('Choose files')).toBeTruthy()
  })

  it('says when a dropped folder cannot be read', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <CertImportWizard open onOpenChange={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    const entry = {
      name: 'certs',
      isFile: true,
      file: (_ok: FileCallback, fail: ErrorCallback) => {
        fail(new DOMException('read failed'))
      },
    }
    fireEvent.drop(screen.getByText('Choose files'), {
      dataTransfer: {
        items: [{ webkitGetAsEntry: () => entry }],
        files: [new File([], 'certs')],
      },
    })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'certs could not be read.',
    )
  })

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
      target: { files: [file('a.pem', f.a + f.i), file('a.key', f.aKey)] },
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
