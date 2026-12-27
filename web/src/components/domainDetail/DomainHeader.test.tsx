import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import type { DomainDetail } from '../../types/domainDetail'
import { DomainHeader } from './DomainHeader'

const toastAdd = vi.hoisted(() => vi.fn())
vi.mock('@/components/ui/toast', () => ({ toast: { add: toastAdd } }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../overview/useAppUrl', () => ({
  useDomainUrl: () => (host: string) => `https://${host}`,
}))

afterEach(() => vi.unstubAllGlobals())

describe('DomainHeader', () => {
  it('reports a failed sync with the server message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'sync refused' }), {
            status: 500,
          }),
        ),
      ),
    )
    const d = {
      hostname: 'a.example.com',
      source: 'cloudflare',
      meta: { pending: false },
    } as unknown as DomainDetail
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <DomainHeader d={d} overall="ok" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(screen.getByRole('button', { name: /more/i }))
    await userEvent.click(
      await screen.findByRole('menuitem', { name: /sync/i }),
    )
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith({
        title: expect.stringContaining('sync refused') as string,
        type: 'error',
      })
    })
  })
})
