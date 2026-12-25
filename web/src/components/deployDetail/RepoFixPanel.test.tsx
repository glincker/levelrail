import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { DeployDetailI18n } from '../../test/deployDetailI18n'
import type { RepoFixPreview } from '../../types/repoFix'
import { RepoFixPanel } from './RepoFixPanel'

const preview: RepoFixPreview = {
  deploy_id: 'dep_1',
  repo: 'acme/web',
  base: 'main',
  fixes: [
    {
      code: 'node_version',
      path: 'package.json',
      new_file: false,
      changed_since_deploy: false,
      digest: 'd1',
      title: 'Build with Node 22',
      diff: [{ op: '+', text: '"node": "22.x"', line: 4 }],
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('writes nothing until asked, then sends the reviewed digest', async () => {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          init?.method === 'POST'
            ? {
                commit_sha: 'abc',
                pull_request: {
                  number: 7,
                  url: 'https://x/7',
                  head: 'h',
                  base: 'main',
                },
              }
            : preview,
        ),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <DeployDetailI18n>
        <RepoFixPanel appName="web" deployId="dep_1" />
      </DeployDetailI18n>
    </QueryClientProvider>,
  )
  expect(await screen.findByText('+ "node": "22.x"')).toBeInTheDocument()
  expect(fetchMock).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', { name: 'Open pull request' }))
  expect(
    await screen.findByRole('link', { name: 'Pull request #7 is open' }),
  ).toHaveAttribute('href', 'https://x/7')
  expect(fetchMock.mock.calls[1]?.[1]?.body).toBe(
    JSON.stringify({ deploy_id: 'dep_1', code: 'node_version', digest: 'd1' }),
  )
})

it('names a merge request on GitLab', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ ...preview, provider: 'gitlab' })),
      ),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <DeployDetailI18n>
        <RepoFixPanel appName="web" deployId="dep_1" />
      </DeployDetailI18n>
    </QueryClientProvider>,
  )
  expect(
    await screen.findByRole('button', { name: 'Open merge request' }),
  ).toBeInTheDocument()
})
