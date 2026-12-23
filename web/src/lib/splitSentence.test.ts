import { describe, expect, it } from 'vitest'
import { splitSentence } from './splitSentence'

const tail = 'x'.repeat(90)

describe('splitSentence', () => {
  it('keeps short text whole', () => {
    expect(splitSentence('One. Two.')).toEqual({ lead: 'One. Two.', rest: '' })
  })
  it('splits after the first sentence, skipping abbreviations', () => {
    expect(splitSentence(`Use a proxy, e.g. nginx. ${tail}`)).toEqual({
      lead: 'Use a proxy, e.g. nginx.',
      rest: tail,
    })
  })
  it('splits on a full width stop without a space', () => {
    expect(splitSentence(`一つ目。${tail}`)).toEqual({
      lead: '一つ目。',
      rest: tail,
    })
  })
})
