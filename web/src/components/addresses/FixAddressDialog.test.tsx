import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import type { AddressFinding } from '../../queries/appAddresses'
import { AllI18n } from '@/test/allI18n'
import FixAddressDialog from './FixAddressDialog'

vi.mock('@/components/ui/toast', () => ({
  toast: { add: vi.fn() },
}))

const finding: AddressFinding = {
  id: 'f1',
  app: 'web',
  key: 'NEXT_PUBLIC_API_URL',
  current: { scheme: 'http', host: 'api', port: 8080 },
  new: { scheme: 'https', host: 'api.example.com', port: 443 },
  kind: 'browser_internal',
  problems: ['browser_internal'],
  severity: 'error',
  target: 'api',
  message: '',
  fixable: true,
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('FixAddressDialog', () => {
  it.each([
    ['rebuild_maybe', undefined, /may need a rebuild/, 'success'],
    ['failed', 'rule_not_applied', /Network > Private networks/, 'error'],
  ])('explains %s %s', async (status, reason, title, type) => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        const { dry_run } = JSON.parse(init?.body as string) as {
          dry_run: boolean
        }
        const item = dry_run ? { status: 'planned' } : { status, reason }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              app: 'web',
              dry_run,
              plan_hash: 'h',
              items: [{ finding, ...item }],
              restarted: false,
            }),
            { status: 200 },
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <FixAddressDialog finding={finding} onClose={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await screen.findByText('web restarts.')
    await userEvent.click(screen.getByRole('button', { name: 'Apply fix' }))
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith({
        title: expect.stringMatching(title) as string,
        type,
      })
    })
  })

  it('asks for a rebuild instead of reporting a build time value as fixed', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      const { dry_run } = JSON.parse(init?.body as string) as {
        dry_run: boolean
      }
      return Promise.resolve(
        new Response(
          JSON.stringify({
            app: 'web',
            dry_run,
            plan_hash: 'h',
            items: [
              { finding, status: dry_run ? 'planned' : 'rebuild_required' },
            ],
            restarted: false,
            rebuild_required: true,
          }),
          { status: 200 },
        ),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <FixAddressDialog finding={finding} onClose={vi.fn()} />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/applies after a rebuild/)).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Apply fix' }))
    await waitFor(() => {
      expect(toast.add).toHaveBeenCalledWith({
        title: 'Saved the address in web. Rebuild the app to apply it.',
        type: 'success',
      })
    })
    expect(fetchMock).toHaveBeenLastCalledWith(
      '/api/v1/apps/web/addresses/fix',
      expect.objectContaining({ method: 'POST' }),
    )
  })
})
