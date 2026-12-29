import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { SupplyChainExceptionsPanel } from './SupplyChainExceptionsPanel'
import type { ScanException } from '../types/supplyChain'
import { SecurityI18n } from '@/test/securityI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function res(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

describe('SupplyChainExceptionsPanel', () => {
  let list: ScanException[]
  let posts: Record<string, string>[]
  let deletes: string[]

  beforeEach(() => {
    posts = []
    deletes = []
    list = [
      {
        id: 'e1',
        vuln_id: 'CVE-2024-0001',
        owner: 'sam',
        reason: 'no fix yet',
        expires_at: '2099-01-01T00:00:00Z',
        expired: false,
        created_at: '2026-01-01T00:00:00Z',
      },
      {
        id: 'e2',
        vuln_id: 'CVE-2023-0002',
        owner: 'kit',
        reason: 'old',
        expires_at: '2020-01-01T00:00:00Z',
        expired: true,
        created_at: '2019-01-01T00:00:00Z',
      },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url =
          typeof input === 'string'
            ? input
            : input instanceof URL
              ? input.href
              : input.url
        const method = init?.method ?? 'GET'
        if (method === 'POST') {
          posts.push(JSON.parse(init?.body as string) as Record<string, string>)
          return Promise.resolve(res(list[0], 201))
        }
        if (method === 'DELETE') {
          deletes.push(url)
          return Promise.resolve(res(null, 204))
        }
        return Promise.resolve(res({ exceptions: list, max_days: 60 }))
      }),
    )
  })

  function renderPanel() {
    render(
      <SecurityI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <SupplyChainExceptionsPanel appName="web" />
        </QueryClientProvider>
      </SecurityI18n>,
    )
  }

  it('lists exceptions and marks the expired one', async () => {
    renderPanel()
    expect(await screen.findByText('CVE-2024-0001')).toBeInTheDocument()
    expect(screen.getByText('CVE-2023-0002')).toBeInTheDocument()
    expect(screen.getAllByText(/expired/i).length).toBeGreaterThan(0)
  })

  it('adds an exception with an expiry inside the cap', async () => {
    const user = userEvent.setup()
    renderPanel()
    await screen.findByText('CVE-2024-0001')
    await user.type(screen.getByLabelText(/vulnerability id/i), 'CVE-2025-1111')
    await user.type(screen.getByLabelText(/^owner/i), 'ana')
    await user.type(screen.getByLabelText(/^reason/i), 'waiting on upstream')
    await user.click(screen.getByRole('button', { name: /add exception/i }))
    await waitFor(() => expect(posts).toHaveLength(1))
    const body = posts[0]
    expect(body?.vuln_id).toBe('CVE-2025-1111')
    const days =
      (new Date(body?.expires_at ?? '').getTime() - Date.now()) / 86_400_000
    expect(days).toBeGreaterThan(0)
    expect(days).toBeLessThanOrEqual(60)
  })

  it('blocks an expiry above the cap', async () => {
    const user = userEvent.setup()
    renderPanel()
    await screen.findByText('CVE-2024-0001')
    const days = screen.getByLabelText(/expires in/i)
    await user.clear(days)
    await user.type(days, '61')
    expect(
      screen.getByRole('button', { name: /add exception/i }),
    ).toBeDisabled()
  })

  it('removes an exception', async () => {
    const user = userEvent.setup()
    renderPanel()
    await screen.findByText('CVE-2024-0001')
    await user.click(
      screen.getAllByRole('button', { name: /remove exception/i })[0]!,
    )
    await waitFor(() =>
      expect(deletes).toEqual(['/api/v1/apps/web/supply-chain/exceptions/e1']),
    )
  })

  it('downloads the VEX document', async () => {
    const user = userEvent.setup()
    const createUrl = vi.fn(() => 'blob:vex')
    URL.createObjectURL = createUrl
    URL.revokeObjectURL = vi.fn()
    const fetchMock = vi.fn((input: string) =>
      Promise.resolve(
        input.endsWith('/supply-chain/vex')
          ? ({
              ok: true,
              status: 200,
              blob: () => Promise.resolve(new Blob(['{}'])),
            } as unknown as Response)
          : res({ exceptions: list, max_days: 60 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {})
    renderPanel()
    await user.click(
      await screen.findByRole('button', { name: /download vex/i }),
    )
    await waitFor(() => expect(click).toHaveBeenCalled())
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/apps/web/supply-chain/vex')
    expect(createUrl).toHaveBeenCalled()
    click.mockRestore()
  })

  it('offers no VEX download without exceptions', async () => {
    list = []
    renderPanel()
    await screen.findByText(/no exceptions/i)
    expect(screen.queryByRole('button', { name: /download vex/i })).toBeNull()
  })

  it('shows a load failure with retry instead of nothing', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn(() => Promise.resolve(res({ error: 'boom' }, 500)))
    vi.stubGlobal('fetch', fetchMock)
    renderPanel()
    const retry = await screen.findByRole('button', {
      name: /retry|try again/i,
    })
    const calls = fetchMock.mock.calls.length
    await user.click(retry)
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(calls),
    )
  })
})
