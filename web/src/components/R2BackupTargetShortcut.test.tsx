import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { TargetSetupForm } from './backups/TargetSetupForm'

vi.mock('../queries/cloudflareHub', () => ({
  useCloudflareHub: () => ({ data: { connected: true } }),
}))
vi.mock('../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('R2 shortcut in the backup destination form', () => {
  it('opens the bucket picker listing connected buckets', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/r2/buckets')
                ? { buckets: [{ name: 'nightly' }], sources: {} }
                : url.includes('field-descriptors')
                  ? { fields: [] }
                  : [],
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<TargetSetupForm onCreated={() => undefined} />)
    fireEvent.click(screen.getByRole('button', { name: /R2/ }))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
  })
})
