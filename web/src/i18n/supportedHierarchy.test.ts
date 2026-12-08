import { describe, expect, it } from 'vitest'
import i18n from './index'
import { SUPPORTED_LANGUAGES } from './supported'

describe('supported languages resolve to their own files', () => {
  it.each(SUPPORTED_LANGUAGES)('%s', (code) => {
    const utils = i18n.services.languageUtils as {
      toResolveHierarchy: (code: string) => string[]
    }
    expect(utils.toResolveHierarchy(code)[0]).toBe(code)
  })
})
