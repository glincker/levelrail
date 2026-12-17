import { describe, expect, it } from 'vitest'
import { applyNewAppView, parseNewAppView } from './newAppView'

describe('newAppView', () => {
  it('restores valid params and drops unknown values', () => {
    expect(
      parseNewAppView({ from: 'template', step: 'review', q: ' redis ' }),
    ).toEqual({ from: 'template', step: 'review', way: undefined, q: 'redis' })
    expect(
      parseNewAppView({ from: 'static', step: 'deploy', way: 'ftp' }),
    ).toEqual({ from: undefined, step: 'source', way: undefined, q: undefined })
  })

  it('keeps foreign params and drops defaults', () => {
    expect(
      applyNewAppView(
        { from: 'git', step: 'findings', ref: 'x' },
        { step: 'source', from: 'image', q: '' },
      ),
    ).toEqual({ from: 'image', ref: 'x' })
  })
})
