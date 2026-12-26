import { describe, expect, it } from 'vitest'
import { pastedEnv } from './envPaste'

describe('pastedEnv', () => {
  it('reads one assignment or a block', () => {
    expect(pastedEnv('export A="1 2"')).toEqual([{ key: 'A', value: '1 2' }])
    expect(pastedEnv('# x\r\nA=1\r\nB=2\r\n')).toHaveLength(2)
  })

  it('leaves a plain name or mixed text alone', () => {
    expect(pastedEnv('DATABASE_URL')).toBeNull()
    expect(pastedEnv('https://host/?a=1')).toBeNull()
    expect(pastedEnv('A=1\nnot a pair')).toBeNull()
  })
})
