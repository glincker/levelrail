import { afterEach, describe, expect, it, vi } from 'vitest'
import { removeSampleProject, SAMPLE_PROJECT } from '../../lib/sampleProject'
import { SAMPLE_APP } from '../../lib/firstApp'

function respond(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

function stubServer(appProject: string) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'DELETE') return respond({}, 200)
    if (url === '/api/v1/projects') {
      return respond([{ id: 'p1', name: SAMPLE_PROJECT.project }])
    }
    if (url === '/api/v1/apps') return respond([{ name: SAMPLE_PROJECT.app }])
    if (url === '/api/v1/databases') {
      return respond([{ name: SAMPLE_PROJECT.database }])
    }
    if (url.startsWith('/api/v1/apps/')) {
      return respond({
        name: SAMPLE_PROJECT.app,
        image: SAMPLE_APP.image,
        project_id: appProject,
      })
    }
    return respond({
      name: SAMPLE_PROJECT.database,
      engine: SAMPLE_PROJECT.engine,
      project_id: 'p1',
    })
  })
  vi.stubGlobal('fetch', fetchMock)
  return () =>
    fetchMock.mock.calls
      .filter(([, init]) => init?.method === 'DELETE')
      .map(([url]) => url)
}

function remember(owned: { app: boolean; database: boolean }) {
  window.localStorage.setItem(
    'levelrail.sample-project',
    JSON.stringify({ projectId: 'p1', ...owned }),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.clear()
})

describe('removeSampleProject', () => {
  it('refuses a same-named project the sample did not create', async () => {
    const deleted = stubServer('p1')
    await expect(removeSampleProject()).rejects.toThrow('not created')
    expect(deleted()).toHaveLength(0)
  })

  it('deletes what the sample created', async () => {
    remember({ app: true, database: true })
    const deleted = stubServer('p1')
    await removeSampleProject()
    expect(deleted()).toHaveLength(3)
    expect(deleted().join(' ')).not.toContain('force')
  })

  it('leaves a database the sample did not create alone', async () => {
    remember({ app: true, database: false })
    const deleted = stubServer('p1')
    await removeSampleProject()
    expect(deleted()).toHaveLength(1)
    expect(deleted()[0]).toContain('/api/v1/apps/')
  })

  it('leaves a same-named app outside the sample project alone', async () => {
    remember({ app: true, database: true })
    const deleted = stubServer('mine')
    await removeSampleProject()
    expect(deleted()).toHaveLength(1)
    expect(deleted()[0]).toContain('/api/v1/databases/')
  })
})
