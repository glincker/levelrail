import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { CertRotateDialog } from './CertRotateDialog'

const item = (id: string, action: string) => ({
  kind: 'library',
  id,
  name: `${id}.example.test`,
  action,
  hosts: [`${id}.example.test`],
  risk: 'low',
  status: 'planned',
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CertRotateDialog', () => {
  it('groups the plan by action and starts the job after the preview', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        if (url.endsWith('/plan')) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                items: [
                  item('a', 'company_ca_request'),
                  item('b', 'reissue_acme'),
                ],
                summary: {
                  total: 2,
                  by_action: {},
                  hosts_at_risk: ['b.example.test'],
                  pending_tasks: 1,
                },
              }),
            ),
          )
        }
        const job = { id: 'job1', status: 'done', items: [] }
        return Promise.resolve(
          new Response(JSON.stringify(job), { status: 202 }),
        )
      }),
    )
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <AllI18n>
          <CertRotateDialog
            selection={{ library: ['a'] }}
            onClose={() => undefined}
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Ask your CA (1)')).toBeTruthy()
    expect(screen.getByText('New automatic certificate (1)')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Rotate 2' }))
    await waitFor(() => {
      expect(calls).toContain('POST /api/v1/tls/rotate/apply')
    })
  })
})
