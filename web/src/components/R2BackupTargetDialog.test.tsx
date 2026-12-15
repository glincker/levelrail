import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { R2BackupTargetDialog } from './R2BackupTargetDialog'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

function parseBody(init: RequestInit): Record<string, unknown> {
  return typeof init.body === 'string'
    ? (JSON.parse(init.body) as Record<string, unknown>)
    : {}
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('R2BackupTargetDialog', () => {
  it('sends create_bucket when the toggle is on and no keys when minting', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          bodies.push({ url, body: parseBody(init) })
          return Promise.resolve(new Response(JSON.stringify({ target: {} })))
        }
        if (url === '/api/v1/cloudflare') {
          return Promise.resolve(
            new Response(JSON.stringify({ connected: true })),
          )
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({ buckets: [], sources: { cloudflare: 'ok' } }),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <R2BackupTargetDialog />
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /r2.trigger/ }))
    await user.click(screen.getByRole('checkbox', { name: 'r2.createBucket' }))
    await user.type(screen.getByLabelText('r2.newBucket'), 'my-backups')
    await user.click(screen.getByRole('button', { name: 'r2.submit' }))
    await waitFor(() => {
      expect(bodies).toHaveLength(1)
    })
    expect(bodies[0]).toEqual({
      url: '/api/v1/cloudflare/r2/buckets/my-backups/backup-target',
      body: { name: 'r2-my-backups', create_bucket: true, dry_run: false },
    })
  })
})
