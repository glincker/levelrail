import { describe, expect, it } from 'vitest'
import { volumeNameFor } from './volumeName'

describe('volumeNameFor', () => {
  it.each([
    ['/var/lib/postgresql/data', [], 'data'],
    ['/data/db', ['db'], 'db-2'],
    ['/', [], 'data'],
    ['/var/lib/My_Files', [], 'my-files'],
    ['/srv/123', [], 'data'],
  ])('%s', (path, taken, want) => {
    expect(volumeNameFor(path, taken)).toBe(want)
  })
})
