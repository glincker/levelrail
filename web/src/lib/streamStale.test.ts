import { afterEach, describe, expect, it } from 'vitest'
import {
  getConnectionSnapshot,
  markStreamLive,
  markStreamStale,
  resetConnectionForTests,
} from './connectionStore'

afterEach(resetConnectionForTests)

describe('stream staleness', () => {
  it('keeps the first time heard and clears on reconnect', () => {
    markStreamStale(1000)
    markStreamStale(2000)
    expect(getConnectionSnapshot().staleSince).toBe(1000)
    markStreamLive()
    expect(getConnectionSnapshot().staleSince).toBeNull()
  })
})
