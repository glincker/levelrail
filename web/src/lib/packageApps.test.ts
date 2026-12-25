import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, nextAnalysis } from '../test/newAppFixtures'
import { createPackageApp, packageMissingEnv } from './packageApps'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('packageMissingEnv', () => {
  it('lists required variables that no database provides', () => {
    expect(packageMissingEnv(nextAnalysis).map((k) => k.key)).toEqual([
      'NEXTAUTH_SECRET',
    ])
  })

  it('asks nothing when the analysis requires nothing', () => {
    expect(packageMissingEnv({ ...nextAnalysis, env: [] })).toEqual([])
  })
})

describe('createPackageApp', () => {
  it('reports the app as created when saving watch paths fails', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url =
        typeof input === 'string'
          ? input
          : input instanceof URL
            ? input.href
            : input.url
      if (url.endsWith('/deploy-settings')) {
        return Promise.resolve(new Response('{}', { status: 500 }))
      }
      return Promise.resolve(jsonResponse({ id: 'att1' }))
    })
    await expect(
      createPackageApp(
        {
          provider: 'manual',
          repoUrl: 'https://github.com/acme/mono.git',
          branch: 'main',
        },
        {
          name: 'web',
          dir: 'apps/web',
          tool: 'pnpm-workspace',
          depends_on: [],
          watch_paths: ['apps/web/**'],
        },
        { ...nextAnalysis, databases: [] },
      ),
    ).rejects.toMatchObject({ step: 'source', appCreated: true })
  })
})
