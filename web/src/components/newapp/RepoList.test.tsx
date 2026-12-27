import { render, screen } from '@testing-library/react'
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
} as NormalizedRepoOption

function renderList(query: string, accessLinks?: GitHubAccessLink[]) {
  render(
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
    </NewAppI18n>,
  )
}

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
