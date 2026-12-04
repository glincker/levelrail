import { describe, expect, it } from 'vitest'
import { DOCUMENT_ENGINES, hasExplorer } from './engines'

describe('explorer engine capability', () => {
  it('browses DocumentDB with the document explorer', () => {
    expect(DOCUMENT_ENGINES.has('documentdb')).toBe(true)
  })

  it.each(['postgres', 'mongodb', 'documentdb', 'redis', 'dynamodb', 'qdrant'])(
    '%s has an explorer',
    (engine) => {
      expect(hasExplorer(engine)).toBe(true)
    },
  )
})
