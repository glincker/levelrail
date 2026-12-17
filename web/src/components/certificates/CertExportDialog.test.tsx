import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertExportDialog } from './CertExportDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

function mount() {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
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
        bodies.push(JSON.parse(String(init?.body)))
        return Promise.resolve(
          new Response('x', {
            status: 200,
            headers: { 'Content-Disposition': 'attachment; filename="a.zip"' },
          }),
        )
      }),
    )
    vi.stubGlobal('URL', { createObjectURL: () => 'blob:x', revokeObjectURL: () => undefined })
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
})
