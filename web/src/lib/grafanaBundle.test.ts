import { describe, expect, it } from 'vitest'
import { grafanaBundle } from './grafanaBundle'

describe('grafanaBundle', () => {
  it('points at this server and holds no token', () => {
    const [datasources, , dashboard] = grafanaBundle(
      'https://panel.example.com/',
    )
    expect(datasources?.text).toContain('https://panel.example.com/api/v1/loki')
    expect(datasources?.text).toContain('${LEVELRAIL_TOKEN}')
    expect(() => JSON.parse(dashboard?.text ?? '') as unknown).not.toThrow()
  })
})
