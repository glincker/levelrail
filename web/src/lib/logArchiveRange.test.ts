import { gzipSync } from 'node:zlib'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  fetchLogRange,
  RangeTooLargeError,
  selectChunks,
} from './logArchiveRange'

const at = (iso: string) => Date.parse(iso)
const key = (iso: string) => `logs/api/${at(iso)}000000.ndjson.gz`
const line = (ts: string, message: string) =>
  JSON.stringify({ resource: 'service:api', ts, message })

function mockArchive(objects: Record<string, string[]>) {
  const keys = Object.keys(objects)
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const params = new URL(url, 'http://x').searchParams
      const wanted = params.get('key')
      if (wanted) {
        const data = gzipSync(`${(objects[wanted] ?? []).join('\n')}\n`)
        return Promise.resolve(new Response(new Uint8Array(data)))
      }
      // one object per page, so the cursor is followed
      const i = Number(params.get('cursor') ?? 0)
      return Promise.resolve(
        Response.json({
          objects: [{ key: keys[i], size: 1, last_modified: '' }],
          next: i + 1 < keys.length ? String(i + 1) : undefined,
        }),
      )
    }),
  )
}

const range = {
  target: 'bkt',
  app: 'api',
  fromMs: at('2026-01-06T14:10:00Z'),
  toMs: at('2026-01-06T15:00:00Z'),
  grep: '',
}

afterEach(() => vi.unstubAllGlobals())

describe('selectChunks', () => {
  it('keeps the first hour from its start and excludes the end', () => {
    const objects = [
      '2026-01-06T13:59:00Z',
      '2026-01-06T14:00:00Z',
      '2026-01-06T15:00:00Z',
    ].map((t) => ({ key: key(t), size: 1, last_modified: '' }))
    expect(
      selectChunks(objects, range.fromMs, range.toMs).map((c) => c.key),
    ).toEqual([key('2026-01-06T14:00:00Z')])
  })
})

describe('fetchLogRange', () => {
  it('filters by time and text and drops duplicate lines', async () => {
    const early = line('2026-01-06T14:05:00Z', 'boom early')
    const hit = line('2026-01-06T14:20:00.123456789Z', 'boom')
    const other = line('2026-01-06T14:21:00Z', 'fine')
    mockArchive({
      [key('2026-01-06T14:00:00Z')]: [early, hit, other],
      [key('2026-01-06T14:01:00Z')]: [hit],
    })
    const got = await fetchLogRange({ ...range, grep: 'boom' })
    expect(got.lines).toBe(1)
    expect(got.blob.size).toBe(hit.length + 1)
  })

  it('stops when the unpacked size is over the limit', async () => {
    mockArchive({
      [key('2026-01-06T14:00:00Z')]: [line('2026-01-06T14:20:00Z', 'x')],
    })
    await expect(
      fetchLogRange({ ...range, maxBytes: 10 }),
    ).rejects.toBeInstanceOf(RangeTooLargeError)
  })
})
