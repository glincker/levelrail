import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import { describe, expect, it, vi } from 'vitest'
import { NewAppI18n } from '../../test/newAppI18n'
import type { GitHubAccessLink } from '../../hooks/useConnectedRepos'
import type { NormalizedRepoOption } from '../../lib/gitRepoOptions'
import { RepoList } from './RepoList'

const URL = 'https://github.com/organizations/acme/settings/installations/7'
const LINK: GitHubAccessLink = { id: 1, account: 'acme', url: URL }
const NAME = 'Add repository access on GitHub (acme)'
const REPO = {
  key: 'a',
  displayPath: 'acme/web',
  defaultBranch: 'main',
  cloneUrl: 'https://github.com/acme/web.git',
} as NormalizedRepoOption

function renderList(query: string, accessLinks?: GitHubAccessLink[]) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <NewAppI18n>
        <RepoList
          repos={[REPO]}
          accessLinks={accessLinks}
          loading={false}
          query={query}
          urlCandidate={null}
          hasError={false}
          refreshing={false}
          onPick={vi.fn()}
          onUseUrl={vi.fn()}
          onRefresh={vi.fn()}
        />
      </NewAppI18n>
    </QueryClientProvider>,
  )
}

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    'aria-label': label,
  }: {
    children?: ReactNode
    'aria-label'?: string
  }) => (
    <a href="#" aria-label={label}>
      {children}
    </a>
  ),
}))

vi.mock('../../queries/gitSourceUse', () => ({
  repoIdentity: () => 'repo',
  useDeployedRepos: () => new Map([['repo', deployed]]),
}))

let deployed: string[] = []

describe('RepoList deployed apps', () => {
  it('shows two names and counts the rest', () => {
    deployed = ['api', 'web', 'worker', 'cron', 'docs']
    // jsdom has no layout, so the virtual rows need a height to mount.
    const rect = vi
      .spyOn(Element.prototype, 'clientHeight', 'get')
      .mockReturnValue(400)
    const width = vi
      .spyOn(Element.prototype, 'clientWidth', 'get')
      .mockReturnValue(400)
    renderList('')
    expect(screen.getByRole('link', { name: 'Open api' })).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Open web' })).toBeTruthy()
    expect(screen.queryByRole('link', { name: 'Open worker' })).toBeNull()
    expect(screen.getByText('+3')).toBeTruthy()
    expect(screen.getByText('and 3 more: worker, cron, docs')).toBeTruthy()
    rect.mockRestore()
    width.mockRestore()
    deployed = []
  })
})

describe('RepoList repository access', () => {
  it.each(['', 'missing'])(
    'links to the installation settings with refresh, query "%s"',
    (query) => {
      renderList(query, [LINK])
      expect(
        screen.getByRole('link', { name: NAME }).getAttribute('href'),
      ).toBe(URL)
      expect(
        screen.getByRole('button', { name: 'Refresh repositories' }),
      ).toBeTruthy()
    },
  )

  it('shows nothing without an installation link', () => {
    renderList('missing')
    expect(screen.queryByRole('link')).toBeNull()
  })
})
