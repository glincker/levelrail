import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EnvironmentEnvCompareView } from './EnvironmentEnvCompareView'
import type { EnvironmentCompare } from '../types/environmentCompare'

vi.mock('./PromoteAllDialog', () => ({ PromoteAllDialog: () => null }))

const bodyText = (init?: RequestInit) =>
  typeof init?.body === 'string' ? init.body : '{}'

const env = (id: string, name: string) =>
  ({ id, name, project_id: 'proj_1' }) as EnvironmentCompare['a']['environment']

const compare: EnvironmentCompare = {
  project_id: 'proj_1',
  a: {
    environment: env('env_a', 'staging'),
    env: [{ key: 'ONLY_A', value: 'x', secret: false }],
  },
  b: { environment: env('env_b', 'production'), env: [] },
  diff: [{ key: 'ONLY_A', secret: false, status: 'only_in_a', a: 'x' }],
  note: 'note',
}

describe('EnvironmentEnvCompareView copy', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('runs a dry run first, then copies the chosen key', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementation((_url: string, init?: RequestInit) => {
        const body = JSON.parse(bodyText(init)) as {
          dry_run: boolean
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              from_environment_id: 'env_a',
              environment_id: 'env_b',
              dry_run: body.dry_run,
              results: [{ key: 'ONLY_A', action: 'add', secret: false }],
            }),
            { status: 200 },
          ),
        )
      })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <EnvironmentEnvCompareView compare={compare} projectId="proj_1" />
      </QueryClientProvider>,
    )

    await userEvent.click(
      screen.getByRole('checkbox', { name: 'compare.selectRow' }),
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'compare.copySelected' }),
    )

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    const first = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(first[0]).toBe('/api/v1/environments/env_b/env/copy')
    expect(JSON.parse(bodyText(first[1]))).toMatchObject({
      from_environment_id: 'env_a',
      keys: ['ONLY_A'],
      dry_run: true,
    })

    const apply = await screen.findByRole('button', {
      name: 'compare.copyDialog.apply',
    })
    await userEvent.click(apply)
    // Usage reads also go through fetch, so count only the copy calls.
    const copies = () =>
      (fetchMock.mock.calls as [string, RequestInit][]).filter(([url]) =>
        url.endsWith('/env/copy'),
      )
    await waitFor(() => expect(copies()).toHaveLength(2))
    const second = copies()[1]!
    expect(JSON.parse(bodyText(second[1]))).toMatchObject({
      dry_run: false,
    })
  })
})

describe('EnvironmentEnvCompareView filter', () => {
  it('narrows rows by key', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <EnvironmentEnvCompareView compare={compare} projectId="proj_1" />
      </QueryClientProvider>,
    )

    await userEvent.type(
      screen.getByRole('searchbox', { name: 'compare.filterKeys' }),
      'nope',
    )

    expect(screen.queryByText('ONLY_A')).toBeNull()
    expect(screen.getByText('compare.noMatch')).toBeDefined()
  })
})
