import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { ProtectPlanDialog } from './ProtectPlanDialog'

const item = { action: 'schedule', kind: 'database', name: 'pg' }

describe('ProtectPlanDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('previews the plan and shows per item results after applying', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const applied = init?.method === 'POST'
        const body = url.includes('coverage')
          ? { resources: [], targets: [] }
          : {
              applied,
              items: [
                applied
                  ? { ...item, status: 'denied', reason: 'needs access' }
                  : { ...item, status: 'planned' },
              ],
              gaps: [],
            }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ProtectPlanDialog onClose={() => undefined} />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Planned')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Apply plan' }))
    expect(await screen.findByText('needs access')).toBeInTheDocument()
    expect(screen.getByText('Denied')).toBeInTheDocument()
  })
})
