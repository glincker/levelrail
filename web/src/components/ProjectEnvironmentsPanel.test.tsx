import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { ProjectEnvironmentsPanel } from './ProjectEnvironmentsPanel'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { count?: number }) =>
      o?.count === undefined ? key : `${key}:${String(o.count)}`,
  }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
let appsFail = false
vi.mock('./LoadError', () => ({
  LoadError: () => <p>load failed</p>,
}))
vi.mock('@tanstack/react-query', async (original) => ({
  ...(await original<typeof import('@tanstack/react-query')>()),
  useQuery: ({ queryKey }: { queryKey: readonly unknown[] }) => ({
    isError: appsFail && queryKey[0] === 'apps',
    data:
      queryKey[0] === 'apps' && !appsFail
        ? [
            {
              name: 'web',
              environment_id: 'e1',
              status: { label: 'Failed', variant: 'destructive' },
            },
          ]
        : undefined,
  }),
}))
vi.mock('../queries/environments', () => ({
  useEnvironments: () => ({ data: [{ id: 'e1', name: 'staging' }] }),
  useCreateEnvironmentLadder: () => ({ mutate: vi.fn(), isPending: false }),
  useSetDefaultEnvironment: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./CreateEnvironmentDialog', () => ({
  CreateEnvironmentDialog: () => null,
}))
vi.mock('./DeleteEnvironmentDialog', () => ({
  DeleteEnvironmentDialog: () => null,
}))

describe('ProjectEnvironmentsPanel', () => {
  it('marks an environment with failing apps', () => {
    render(<ProjectEnvironmentsPanel projectId="p1" />)
    expect(screen.getByText('panel.failing:1')).toBeTruthy()
  })

  it('says the load failed', () => {
    appsFail = true
    render(<ProjectEnvironmentsPanel projectId="p1" />)
    expect(screen.getByText('load failed')).toBeTruthy()
    appsFail = false
  })
})
