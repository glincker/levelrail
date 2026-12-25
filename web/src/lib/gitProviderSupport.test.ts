import { describe, expect, it } from 'vitest'
import { isAzureDevOpsSource } from './gitProviderSupport'

describe('isAzureDevOpsSource', () => {
  it.each([
    [{ connection: { provider: 'azure_devops' }, repo_url: '' }, true],
    [
      {
        connection: { provider: 'gitlab' },
        repo_url: 'https://dev.azure.com/a/b/_git/c',
      },
      false,
    ],
    [{ repo_url: 'https://dev.azure.com/acme/Shop/_git/app' }, true],
    [{ repo_url: 'git@ssh.dev.azure.com:v3/acme/Shop/app' }, true],
    [{ repo_url: 'https://acme.visualstudio.com/Shop/_git/app' }, true],
    [{ repo_url: 'https://dev.azure.com.evil.test/a' }, false],
    [{ repo_url: 'https://github.com/org/web.git' }, false],
    [undefined, false],
  ])('%j is %s', (source, want) => {
    expect(isAzureDevOpsSource(source)).toBe(want)
  })
})
