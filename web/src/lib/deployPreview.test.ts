import { describe, expect, it } from 'vitest'
import { deployPreviewChips } from './deployPreview'

describe('deployPreviewChips', () => {
  it('keeps only steps that would deploy', () => {
    const chips = deployPreviewChips([
      { ref: 'app:web', kind: 'app', name: 'web', level: 1, action: 'deploy' },
      { ref: 'db:pg', kind: 'database', name: 'pg', level: 0, action: 'wait' },
    ])
    expect(chips).toEqual([
      { ref: 'app:web', name: 'web', kind: 'app', changes: [] },
    ])
  })

  it('lists image, env and port sub chips', () => {
    const chips = deployPreviewChips([
      {
        ref: 'app:web',
        kind: 'app',
        name: 'web',
        level: 1,
        action: 'deploy',
        changes: {
          image: { from: 'a:1', to: 'a:2' },
          env_added: ['A', 'B'],
          env_removed: ['C'],
          ports: { from: '80', to: '8080' },
        },
      },
    ])
    expect(chips[0]?.changes).toEqual([
      { kind: 'image', count: 1 },
      { kind: 'env', count: 3 },
      { kind: 'ports', count: 1 },
    ])
  })

  it('handles a missing plan', () => {
    expect(deployPreviewChips(null)).toEqual([])
  })
})
