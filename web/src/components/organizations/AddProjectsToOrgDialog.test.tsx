import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { AddProjectsToOrgDialog } from './AddProjectsToOrgDialog'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  Promise.resolve(new Response(JSON.stringify(body)))

const emptyPlan = {
  apps: ['web'],
  databases: [],
  environments: [],
  pipelines: [],
  env_var_keys: [],
  domains: [],
  blockers: [],
  warnings: [],
}

describe('AddProjectsToOrgDialog', () => {
  it('previews a picked project and files it after the access note', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('dry_run')) return json(emptyPlan)
      if (init?.method === 'PUT') return json({ id: 'p1', org_id: 'o1' })
      return json([
        { id: 'p1', name: 'shop', created_at: '2026-01-01T00:00:00Z' },
        {
          id: 'p2',
          name: 'mine',
          org_id: 'o1',
          created_at: '2026-01-01T00:00:00Z',
        },
      ])
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <AddProjectsToOrgDialog orgId="o1" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: /file a project/i }),
    )
    await userEvent.click(await screen.findByRole('checkbox', { name: 'shop' }))
    expect(screen.queryByRole('checkbox', { name: 'mine' })).toBeNull()
    await screen.findByText(/web/)
    await userEvent.click(
      screen.getByRole('checkbox', { name: /access follows/i }),
    )
    await userEvent.click(screen.getByRole('button', { name: /add 1/i }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/projects/p1/organization',
        expect.objectContaining({ body: JSON.stringify({ org_id: 'o1' }) }),
      )
    })
  })
})
