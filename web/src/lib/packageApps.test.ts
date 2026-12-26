import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, nextAnalysis } from '../test/newAppFixtures'
import {
  createPackageApp,
  nxStaticBuild,
  packageBaseDirectory,
  packageMissingEnv,
} from './packageApps'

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

describe('Nx build root', () => {
  const app = { name: 'web', dir: 'apps/web', tool: 'nx' }

  it('builds an Nx Dockerfile from the repository root only', () => {
    const dockerfile = 'apps/web/Dockerfile'
    expect(packageBaseDirectory({ ...app, dockerfile })).toBe('')
    expect(
      packageBaseDirectory({ ...app, tool: 'pnpm-workspace', dockerfile }),
    ).toBe('apps/web')
  })

  it('prefills an app command and never puts an odd name in it', () => {
    expect(nxStaticBuild(app)).toEqual({
      command: 'npx nx build web',
      publish: 'dist/apps/web',
    })
    expect(nxStaticBuild({ ...app, name: 'web; rm -rf /' }).command).toBe('')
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
