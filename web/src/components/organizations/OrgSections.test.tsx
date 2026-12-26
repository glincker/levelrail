import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import type { ProjectResource } from '../../types/projectDetail'
import { OrgProjectsSection } from './OrgSections'

const toastAdd = vi.hoisted(() => vi.fn())
vi.mock('@/components/ui/toast', () => ({ toast: { add: toastAdd } }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
  useRouter: () => null,
}))

afterEach(() => vi.unstubAllGlobals())

describe('OrgProjectsSection', () => {
  it('reports a failed removal with the server message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'remove refused' }), {
            status: 403,
          }),
        ),
      ),
    )
    const project = {
      id: 'p1',
      name: 'shop',
      created_at: '2026-01-01T00:00:00Z',
    } as ProjectResource
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <OrgProjectsSection
            orgId="o1"
            projects={[project]}
            access={{ canFileProjects: true } as never}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(screen.getByRole('button', { name: /shop/ }))
    await userEvent.click(
      await screen.findByRole('menuitem', { name: /remove/i }),
    )
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith({
        title: expect.stringContaining('remove refused') as string,
        type: 'error',
      })
    })
  })
})
