import type { ReactNode } from 'react'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { HetznerHubPage } from './HetznerHubPage'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({
    children,
    actions,
  }: {
    children?: ReactNode
    actions?: ReactNode
  }) => (
    <div>
      {actions}
      {children}
    </div>
  ),
}))
vi.mock('@/queries/cloudflareGrants', async (orig) => ({
  ...(await orig<typeof import('@/queries/cloudflareGrants')>()),
  useGrantsMe: () => ({ data: { root: true } }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const help = { token_url: 'https://console.hetzner.cloud/', scope: 'read' }
const json = (body: unknown) => new Response(JSON.stringify(body))

describe('HetznerHubPage connect', () => {
  it('sends the token once and clears the input afterwards', async () => {
    let connected = false
    const calls: { method: string; body: string }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        await Promise.resolve()
        const method = init?.method ?? 'GET'
        if (url.startsWith('/api/v1/hetzner/inventory'))
          return json({
            kind: 'servers',
            items: [],
            total: 0,
            limit: 25,
            offset: 0,
          })
        if (method === 'PUT') {
          calls.push({
            method,
            body: typeof init?.body === 'string' ? init.body : '',
          })
          connected = true
        }
        return json({
          connected,
          help,
          ...(connected
            ? {
                check: {
                  status: 'active',
                  valid: true,
                  readable_kinds: [],
                  missing_kinds: [],
                  checked_at: '2026-12-14T10:00:00Z',
                },
              }
            : {}),
        })
      }),
    )
    renderWithQueryI18n(<HetznerHubPage />)
    const input = await screen.findByLabelText<HTMLInputElement>('API token')
    expect(input.type).toBe('password')
    fireEvent.change(input, { target: { value: 'secret-token' } })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(JSON.parse(calls[0]?.body ?? '{}')).toEqual({
      token: 'secret-token',
      allow_narrower: false,
    })
    expect(await screen.findByRole('button', { name: 'Recheck' })).toBeTruthy()
    expect(screen.queryByDisplayValue('secret-token')).toBeNull()
    expect(document.body.textContent).not.toContain('secret-token')
  })
})
