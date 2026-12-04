import { beforeEach, describe, expect, it, vi } from 'vitest'
import { connectGitSource } from './gitSourceConnect'
import { emptyForm } from './gitSourceForm'

const github = vi.fn<(...args: unknown[]) => Promise<Record<string, unknown>>>()
const provider =
  vi.fn<(...args: unknown[]) => Promise<Record<string, unknown>>>()

vi.mock('../queries/githubApp', () => ({
  connectGitHubRepoAsSource: (...args: unknown[]) => github(...args),
}))
vi.mock('../queries/gitConnections', () => ({
  connectRepoAsSource: (...args: unknown[]) => provider(...args),
}))
const update = vi.fn<(...args: unknown[]) => Promise<Record<string, unknown>>>()
vi.mock('../queries/gitSources', () => ({
  updateGitSource: (...args: unknown[]) => update(...args),
}))

beforeEach(() => {
  github.mockResolvedValue({ webhook_registered: true })
  provider.mockResolvedValue({})
  update.mockResolvedValue({})
})

describe('connectGitSource', () => {
  it('leaves unedited build settings out and sends emptied fields', async () => {
    await connectGitSource('web', {
      ...emptyForm(),
      repoUrl: 'https://git.example.com/org/site',
      buildType: 'static',
    })
    const sent = update.mock.calls[0]?.[1] as Record<string, unknown>
    expect(sent).toMatchObject({
      build_path: '',
      base_directory: '',
      additional_services: {},
    })
    for (const key of ['build_command', 'publish_dir', 'databases', 'token']) {
      expect(sent[key]).toBeUndefined()
    }
  })

  it('sends the picked subdirectory on both provider paths', async () => {
    const form = {
      ...emptyForm(),
      repoUrl: 'https://github.com/org/mono',
      baseDirectory: 'services/a',
    }
    await connectGitSource('web', {
      ...form,
      providerRef: { kind: 'github', owner: 'org', repo: 'mono' },
    })
    expect(github).toHaveBeenCalledWith(
      'org',
      'mono',
      expect.objectContaining({ base_directory: 'services/a' }),
    )
    await connectGitSource('web', {
      ...form,
      providerRef: { kind: 'gitlab', connectionId: 'gc_1', repo: '7' },
    })
    expect(provider).toHaveBeenCalledWith(
      'gc_1',
      expect.objectContaining({ base_directory: 'services/a' }),
    )
  })
})
