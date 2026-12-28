import { describe, expect, it, vi } from 'vitest'
import {
  CROSS_NAMESPACES,
  prefetchNamespaces,
  prefetchTargets,
} from './prefetch'

describe('prefetchNamespaces', () => {
  it('loads only unloaded namespaces, in batches, one batch per idle slot', async () => {
    const loaded = new Set(['common'])
    const load = vi.fn((batch: string[]) => {
      batch.forEach((n) => loaded.add(n))
      return Promise.resolve()
    })
    const queue: Array<() => void> = []
    prefetchNamespaces({
      namespaces: ['common', 'a', 'b', 'c'],
      isLoaded: (ns) => loaded.has(ns),
      load,
      schedule: (run) => queue.push(run),
      batchSize: 2,
    })
    expect(load).not.toHaveBeenCalled()
    queue.shift()?.()
    await Promise.resolve()
    await Promise.resolve()
    queue.shift()?.()
    await Promise.resolve()
    await Promise.resolve()
    expect(load.mock.calls).toEqual([[['a', 'b']], [['c']]])
  })

  it('keeps going when a batch fails to load', async () => {
    const load = vi
      .fn<(batch: string[]) => Promise<unknown>>()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(undefined)
    const queue: Array<() => void> = []
    prefetchNamespaces({
      namespaces: ['a', 'b'],
      isLoaded: () => false,
      load,
      schedule: (run) => queue.push(run),
      batchSize: 1,
    })
    queue.shift()?.()
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
    queue.shift()?.()
    expect(load).toHaveBeenCalledTimes(2)
  })
})

describe('prefetchTargets', () => {
  const all = [
    'nodes',
    'nodeMove',
    'nodejsThing',
    'backups',
    'networkProxy',
    'dashboard',
    'settingsIac',
    'volumes',
  ]

  it('keeps the current section, nav targets and cross references only', () => {
    expect(prefetchTargets(all, '/nodes/abc', ['/', '/network/proxy'])).toEqual(
      ['nodes', 'nodeMove', 'backups', 'networkProxy', 'dashboard'],
    )
  })

  it('matches plural section prefixes', () => {
    expect(prefetchTargets(all, '/settings/users', [])).toContain('settingsIac')
  })

  it('skips unrelated namespaces', () => {
    expect(CROSS_NAMESPACES).not.toContain('volumes')
    expect(prefetchTargets(all, '/', [])).not.toContain('volumes')
  })
})
