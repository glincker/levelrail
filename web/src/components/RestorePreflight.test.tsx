import { describe, expect, it, vi, afterEach } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import '../i18n'
import RestorePreflight from './RestorePreflight'

afterEach(() => vi.unstubAllGlobals())

describe('RestorePreflight', () => {
  it('shows the snapshots and the restore command', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              total: 1,
              key_check: 'opens',
              truncated: false,
              command: 'levelrail restore --from x',
              snapshots: [
                {
                  key: 'cp-backups/a',
                  age_seconds: 60,
                  size_bytes: 5,
                  schema: 'compatible',
                },
              ],
            }),
          ),
        ),
      ),
    )
    const { container } = render(
      <QueryClientProvider client={new QueryClient()}>
        <RestorePreflight initialSetupToken="tok" onBack={() => {}} />
      </QueryClientProvider>,
    )
    await screen.findByRole('button', { name: 'Check backups' })
    fireEvent.submit(container.querySelector('form') as HTMLFormElement)
    expect(await screen.findByText('levelrail restore --from x')).toBeDefined()
    expect(screen.getByText('cp-backups/a')).toBeDefined()
  })
})
