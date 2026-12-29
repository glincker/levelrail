import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { defaultBranchName } from '@/lib/gitWriteback'
import { WritebackEditor } from './WritebackEditor'
import { GitWritebackPage } from './GitWritebackPage'

// The docs link needs the brand provider, which is not under test here.
vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label }: { label: string }) => <a href="/help">{label}</a>,
}))

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('@/components/GitRepoListPicker', () => ({
  GitRepoListPicker: ({
    onSelect,
  }: {
    onSelect: (o: { displayPath: string }) => void
  }) => (
    <button type="button" onClick={() => onSelect({ displayPath: 'acme/app' })}>
      pick-repo
    </button>
  ),
}))
vi.mock('./WritebackTree', () => ({ WritebackTree: () => null }))

const AUTHOR = {
  author: { name: 'Levelrail Bot', email: 'bot@example.test' },
  max_files: 20,
  max_file_bytes: 1000,
  branch_prefix: 'levelrail/',
}

function mockApi(commit: { status: number; body: unknown }) {
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      const json = (status: number, body: unknown) =>
        Promise.resolve(
          new Response(JSON.stringify(body), {
            status,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      if (init?.method === 'POST') return json(commit.status, commit.body)
      return json(200, {
        path: 'README.md',
        ref: 'main',
        sha: 'abc',
        size: 5,
        content: 'hello',
      })
    }),
  )
}

async function editAndSubmit() {
  await renderInRouter(
    <WritebackEditor
      owner="acme"
      repo="app"
      source={{ provider: 'github' }}
      path="README.md"
      author={AUTHOR}
      onDone={() => {}}
    />,
  )
  const area = await screen.findByLabelText('File content')
  await userEvent.type(area, ' more')
  await userEvent.click(
    screen.getByRole('button', { name: 'Commit and open PR' }),
  )
}

describe('git write-back', () => {
  beforeEach(() => vi.useRealTimers())
  afterEach(() => vi.unstubAllGlobals())

  it('prefills the branch from the server prefix', () => {
    expect(defaultBranchName('levelrail/', 123456789)).toMatch(
      /^levelrail\/edit-[0-9a-z]{6}$/,
    )
  })

  it('says the commit author failed to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    await renderInRouter(<GitWritebackPage />)
    await userEvent.click(screen.getByRole('button', { name: 'pick-repo' }))
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeInTheDocument()
  })

  it('shows the bot author and a prefilled branch', async () => {
    mockApi({ status: 201, body: {} })
    await renderInRouter(
      <WritebackEditor
        owner="acme"
        repo="app"
        source={{ provider: 'github' }}
        path="README.md"
        author={AUTHOR}
        onDone={() => {}}
      />,
    )
    expect(
      await screen.findByText(/Commits as Levelrail Bot <bot@example.test>/),
    ).toBeInTheDocument()
    expect(screen.getByLabelText<HTMLInputElement>('Branch').value).toMatch(
      /^levelrail\/edit-/,
    )
  })

  it('renders the App write access card on a 409', async () => {
    mockApi({
      status: 409,
      body: {
        error: 'the GitHub App needs contents and pull request write access',
      },
    })
    await editAndSubmit()
    expect(
      await screen.findByText('The GitHub App needs write access'),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Open GitHub App settings' }),
    ).toHaveAttribute('href', '/settings/github-app')
  })

  it('sends the host and account, and points a 409 at git connections', async () => {
    mockApi({ status: 409, body: { error: 'no write access' } })
    await renderInRouter(
      <WritebackEditor
        owner="acme"
        repo="app"
        source={{ provider: 'gitlab', connectionId: 'c1' }}
        path="README.md"
        author={AUTHOR}
        onDone={() => {}}
      />,
    )
    await userEvent.type(await screen.findByLabelText('File content'), ' more')
    await userEvent.click(
      screen.getByRole('button', { name: 'Commit and open PR' }),
    )
    expect(
      await screen.findByRole('link', { name: 'Open git connections' }),
    ).toHaveAttribute('href', '/settings/git-connections')
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/git/repos/acme/app/commits?provider=gitlab&connection=c1',
      expect.anything(),
    )
  })

  it('names the scope an Azure DevOps token needs on a 409', async () => {
    mockApi({ status: 409, body: { error: 'no write access' } })
    await renderInRouter(
      <WritebackEditor
        owner="Shop"
        repo="app"
        source={{ provider: 'azure_devops', connectionId: 'c2' }}
        path="README.md"
        author={AUTHOR}
        onDone={() => {}}
      />,
    )
    await userEvent.type(await screen.findByLabelText('File content'), ' more')
    await userEvent.click(
      screen.getByRole('button', { name: 'Commit and open PR' }),
    )
    expect(
      await screen.findByText(
        'The token needs the Code (read and write) scope.',
      ),
    ).toBeInTheDocument()
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/git/repos/Shop/app/commits?provider=azure_devops&connection=c2',
      expect.anything(),
    )
  })

  it('flags the branch field and hides secret values on a 422', async () => {
    mockApi({
      status: 422,
      body: {
        error: 'commit refused',
        refusals: [{ code: 'default_branch', detail: 'default' }],
        findings: [
          { rule_id: 'aws-key', path: 'README.md', line: 3, fingerprint: 'f1' },
        ],
      },
    })
    await editAndSubmit()
    await waitFor(() =>
      expect(screen.getByLabelText('Branch')).toHaveAttribute(
        'aria-invalid',
        'true',
      ),
    )
    expect(screen.getByText(/README.md line 3 \(aws-key\)/)).toBeInTheDocument()
  })
})
