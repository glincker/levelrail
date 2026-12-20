import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertExportDialog } from './CertExportDialog'

// Replacing the URL global breaks the test runner itself, so only the blob helpers are swapped.
const blobUrl = {
  create: Object.getOwnPropertyDescriptor(URL, 'createObjectURL'),
  revoke: Object.getOwnPropertyDescriptor(URL, 'revokeObjectURL'),
}

function restoreBlobHelper(
  key: 'createObjectURL' | 'revokeObjectURL',
  desc: PropertyDescriptor | undefined,
) {
  if (desc) Object.defineProperty(URL, key, desc)
  else Reflect.deleteProperty(URL, key)
}

afterEach(() => {
  vi.unstubAllGlobals()
  restoreBlobHelper('createObjectURL', blobUrl.create)
  restoreBlobHelper('revokeObjectURL', blobUrl.revoke)
})

function mount() {
  const qc = new QueryClient({
    defaultOptions: { mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={qc}>
      <AllI18n>
        <CertExportDialog
          open
          onOpenChange={() => undefined}
          source={{ kind: 'library', id: 'abc' }}
          label="wild"
        />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('CertExportDialog', () => {
  it('holds the download until the name is typed for a key export', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        bodies.push(JSON.parse(typeof init?.body === 'string' ? init.body : ''))
        return Promise.resolve(
          new Response('x', {
            status: 200,
            headers: { 'Content-Disposition': 'attachment; filename="a.zip"' },
          }),
        )
      }),
    )
    URL.createObjectURL = () => 'blob:x'
    URL.revokeObjectURL = () => undefined
    mount()
    fireEvent.click(screen.getByRole('switch'))
    const button = screen.getByRole('button', { name: 'Download' })
    expect((button as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('Type wild to confirm'), {
      target: { value: 'wild' },
    })
    expect((button as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(button)
    await waitFor(() => {
      expect(bodies).toHaveLength(1)
    })
    expect(bodies[0]).toMatchObject({
      format: 'pem-bundle',
      include_key: true,
      confirm_private_key: true,
    })
  })

  it('prefills the Kubernetes secret name from the display name', () => {
    mount()
    fireEvent.click(screen.getByRole('button', { name: /Kubernetes secret/ }))
    expect(screen.getByLabelText<HTMLInputElement>('Secret name').value).toBe(
      'wild-tls',
    )
  })

  it('asks for a matching password before a pfx download', () => {
    mount()
    fireEvent.click(screen.getByRole('button', { name: /PFX/ }))
    const button = screen.getByRole('button', { name: 'Download' })
    fireEvent.change(screen.getByLabelText('Password'), {
      target: { value: 'longenough1' },
    })
    fireEvent.change(screen.getByLabelText('Type wild to confirm'), {
      target: { value: 'wild' },
    })
    expect((button as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('Repeat the password'), {
      target: { value: 'longenough1' },
    })
    expect((button as HTMLButtonElement).disabled).toBe(false)
  })
})
