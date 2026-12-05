import { describe, expect, it } from 'vitest'
import {
  parsePipelineTestsSearch,
  pipelineTestsQuery,
} from './pipelineTestsSearch'

describe('pipeline tests search', () => {
  it('drops unknown and default values', () => {
    expect(
      parsePipelineTestsSearch({ filter: 'all', test: '-1', offset: 'x' }),
    ).toEqual({
      filter: undefined,
      q: undefined,
      job: undefined,
      ref: undefined,
      test: undefined,
      offset: undefined,
    })
  })

  it('builds the API query from the URL', () => {
    const search = parsePipelineTestsSearch({
      filter: 'flaky',
      q: 'login',
      offset: 50,
    })
    expect(pipelineTestsQuery(search)).toBe(
      'limit=50&filter=flaky&q=login&offset=50',
    )
  })
})
