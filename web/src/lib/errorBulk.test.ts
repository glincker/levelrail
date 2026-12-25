import { describe, expect, it, vi } from 'vitest'
import type { ErrorStatus } from '../types/errorTracking'
import { ApiError } from './apiError'
import { errorBulkItems, errorUndoItems, runErrorBulk } from './errorBulk'

const group = (fingerprint: string, status: ErrorStatus = 'open') => ({
  fingerprint,
  title: fingerprint,
  status,
})

const items = errorBulkItems([group('a'), group('b'), group('c')], 'resolved')

function run(
  send: (fp: string) => Promise<void>,
  read: (fp: string) => Promise<ErrorStatus> = () => Promise.resolve('open'),
  list = items,
) {
  return runErrorBulk(
    list,
    { send, read },
    () => true,
    () => {},
  )
}

const states = (r: Awaited<ReturnType<typeof run>>) =>
  r.results.map((x) => x.state)

describe('errorBulkItems', () => {
  it('skips groups already there and checks only resolved ones', () => {
    const out = errorBulkItems(
      [group('a'), group('b', 'resolved'), group('c', 'ignored')],
      'ignored',
    )
    expect(out.map((i) => [i.fingerprint, i.from, i.check])).toEqual([
      ['a', 'open', false],
      ['b', 'resolved', true],
    ])
  })
})

describe('runErrorBulk', () => {
  it('goes on after a refusal and reports it', async () => {
    const out = await run((fp) =>
      fp === 'b' ? Promise.reject(new ApiError(400, 'bad')) : Promise.resolve(),
    )
    expect(states(out)).toEqual(['done', 'refused', 'done'])
    expect(errorUndoItems(out.results).map((i) => i.fingerprint)).toEqual([
      'a',
      'c',
    ])
  })

  it.each([401, 403, 429])('stops on %i', async (status) => {
    const send = vi.fn(() => Promise.reject(new ApiError(status, 'no')))
    const out = await run(send)
    expect(send).toHaveBeenCalledTimes(1)
    expect(states(out)).toEqual(['refused', 'notSent', 'notSent'])
    expect(out.stopped).not.toBeNull()
  })

  it('reads again after a 5xx and never assumes it worked', async () => {
    const send = vi.fn(() => Promise.reject(new ApiError(502, 'bad gateway')))
    const out = await run(send, (fp) =>
      Promise.resolve(fp === 'a' ? 'resolved' : 'open'),
    )
    expect(states(out)).toEqual(['done', 'unclear', 'unclear'])
    expect(send).toHaveBeenCalledTimes(3)
  })

  it('keeps a lost answer unclear when the read fails too', async () => {
    const out = await run(
      () => Promise.reject(new TypeError('network')),
      () => Promise.reject(new TypeError('network')),
    )
    expect(states(out)).toEqual(['unclear', 'unclear', 'unclear'])
  })

  it('undo restores mixed statuses and leaves a returned error open', async () => {
    const done = await run(
      () => Promise.resolve(),
      () => Promise.resolve('open'),
      errorBulkItems([group('a'), group('b', 'ignored')], 'resolved'),
    )
    const sent: [string, ErrorStatus][] = []
    const undo = await runErrorBulk(
      errorUndoItems(done.results),
      {
        send: (fp, status) => {
          sent.push([fp, status])
          return Promise.resolve()
        },
        read: (fp) => Promise.resolve(fp === 'a' ? 'resolved' : 'open'),
      },
      () => true,
      () => {},
    )
    expect(undo.results.map((r) => r.state)).toEqual(['done', 'changed'])
    expect(sent).toEqual([['a', 'open']])
  })

  it('sends nothing more once the run is left', async () => {
    const send = vi.fn(() => Promise.resolve())
    let live = true
    const out = await runErrorBulk(
      items,
      { send, read: () => Promise.resolve('open') },
      () => live,
      () => {
        live = false
      },
    )
    expect(send).toHaveBeenCalledTimes(1)
    expect(out.results.map((r) => r.state)).toEqual([
      'done',
      'notSent',
      'notSent',
    ])
  })
})
