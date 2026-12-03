import { afterEach, describe, expect, it, vi } from 'vitest'
import { removeSampleProject, SAMPLE_PROJECT } from '../../lib/sampleProject'

function respond(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

function stubServer(appProject: string) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'DELETE') return respond({}, 200)
    if (url === '/api/v1/projects') {
      return respond([{ id: 'p1', name: SAMPLE_PROJECT.project }])
    }
    if (url.startsWith('/api/v1/apps/')) {
      return respond({ name: SAMPLE_PROJECT.app, project_id: appProject })
    }
    return respond({ name: SAMPLE_PROJECT.database, project_id: 'p1' })
  })
  vi.stubGlobal('fetch', fetchMock)
  return () =>
    fetchMock.mock.calls
      .filter(([, init]) => init?.method === 'DELETE')
      .map(([url]) => url)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('removeSampleProject', () => {
  it('deletes the tagged app, database and project', async () => {
    const deleted = stubServer('p1')
    await removeSampleProject()
    expect(deleted()).toHaveLength(3)
    expect(deleted().join(' ')).not.toContain('force')
  })

  it('leaves a same-named app outside the sample project alone', async () => {
    const deleted = stubServer('mine')
    await removeSampleProject()
    expect(deleted()).toHaveLength(1)
    expect(deleted()[0]).toContain('/api/v1/databases/')
  })
})
