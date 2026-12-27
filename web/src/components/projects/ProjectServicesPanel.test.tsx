import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { ProjectServicesPanel } from './ProjectServicesPanel'

const mutate = vi.fn()

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../topology/InfraCanvas', () => ({ InfraCanvas: () => null }))
vi.mock('@tanstack/react-query', async (original) => ({
  ...(await original<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ data: undefined }),
}))
vi.mock('../../queries/projectServices', () => ({
  useProjectServices: () => ({
    isSuccess: true,
    isError: false,
    data: {
      nodes: [
        {
          ref: 'app/web',
          kind: 'app',
          name: 'web',
          health: { label: 'Running', variant: 'success' },
          dns_names: ['web'],
        },
      ],
      edges: [],
    },
  }),
  useProjectRun: () => ({ mutate, isPending: false }),
}))

describe('ProjectServicesPanel', () => {
  it('fetches the plan first and applies only after confirm', () => {
    mutate.mockImplementation(
      (vars: { apply: boolean }, opts: { onSuccess: (r: unknown) => void }) => {
        if (!vars.apply) {
          opts.onSuccess({
            dry_run: true,
            plan: [
              {
                ref: 'app/web',
                kind: 'app',
                name: 'web',
                level: 0,
                action: 'deploy',
              },
            ],
          })
        }
      },
    )
    render(<ProjectServicesPanel projectId="p1" />)
    fireEvent.click(screen.getByRole('button', { name: /deployAll/ }))
    expect(mutate).toHaveBeenCalledTimes(1)
    expect(mutate.mock.calls[0]?.[0]).toEqual({
      action: 'deploy',
      apply: false,
    })
    expect(screen.getByText('web')).toBeTruthy()
    const confirm = screen.getAllByRole('button', { name: 'deployAll' }).pop()
    fireEvent.click(confirm as HTMLElement)
    expect(mutate.mock.calls[1]?.[0]).toEqual({
      action: 'deploy',
      apply: true,
    })
  })

  it('shows the server reason for a failed step', () => {
    mutate.mockImplementation(
      (vars: { apply: boolean }, opts: { onSuccess: (r: unknown) => void }) => {
        opts.onSuccess(
          vars.apply
            ? {
                dry_run: false,
                plan: [],
                result: {
                  action: 'deploy',
                  ok: false,
                  failed: 'web',
                  steps: [
                    {
                      ref: 'app/web',
                      status: 'failed',
                      error: 'status 409: {"error":"deploys are frozen"}',
                    },
                  ],
                },
              }
            : { dry_run: true, plan: [] },
        )
      },
    )
    render(<ProjectServicesPanel projectId="p1" />)
    fireEvent.click(screen.getByRole('button', { name: /deployAll/ }))
    const confirm = screen.getAllByRole('button', { name: 'deployAll' }).pop()
    fireEvent.click(confirm as HTMLElement)
    expect(screen.getByTestId('services-result').textContent).toContain(
      'web: deploys are frozen',
    )
  })
})
