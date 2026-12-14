import { describe, expect, it } from 'vitest'
import { encodePathIndex } from './docsManifest.js'

describe('encodePathIndex', () => {
  it('round-trips the path set', () => {
    const paths = [
      '/guides/a',
      '/guides/ab',
      '/security',
      '/guides',
      '/x',
      '/deploy-config-one',
      '/deploy-config-two',
      '/deploy-config/three',
      '/z/deploy-config',
    ]
    const src = encodePathIndex(paths).replace('export default ', 'return ')
    // The generated module is trusted build output; evaluating it checks the real decoder.
    // eslint-disable-next-line @typescript-eslint/no-implied-eval
    const run = new Function(src) as () => Set<string>
    expect([...run()].sort()).toEqual([...paths].sort())
  })
})
