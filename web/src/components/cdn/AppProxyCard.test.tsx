import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CdnI18n } from '../../test/cdnI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppProxyCard } from './AppProxyCard'

vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

afterEach(() => vi.unstubAllGlobals())

describe('AppProxyCard records check', () => {
  it('runs a dry run first and only then offers Fix', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const posted = init?.method === 'POST'
        if (posted) bodies.push(init.body as string)
        const dry = posted && (init.body as string).includes('true')
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              posted
                ? {
                    dry_run: dry,
                    updated: 0,
                    failed: 0,
                    records: [
                      {
                        domain: 'a.example.com',
                        name: 'a',
                        type: 'A',
                        result: dry ? 'would_update' : 'updated',
                      },
                    ],
                  }
                : {
                    app: 'web',
                    proxied: true,
                    global_proxied: false,
                    effective: true,
                  },
            ),
        } as Response)
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <CdnI18n>
          <AppProxyCard app="web" />
        </CdnI18n>
      </QueryClientProvider>,
    )
    const check = await screen.findByRole('button', { name: 'Check records' })
    expect(screen.queryByRole('button', { name: 'Fix' })).toBeNull()
    fireEvent.click(check)
    fireEvent.click(await screen.findByRole('button', { name: 'Fix' }))
    await waitFor(() =>
      expect(bodies).toEqual(['{"dry_run":true}', '{"dry_run":false}']),
    )
  })
})
