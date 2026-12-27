import { describe, expect, it } from 'vitest'
import { planMonitorImport } from './monitorImport'

describe('planMonitorImport', () => {
  it('maps a Kuma backup and names what it leaves out', () => {
    const plan = planMonitorImport(
      JSON.stringify({
        monitorList: [
          {
            name: 'web',
            type: 'keyword',
            url: 'https://a.test',
            keyword: 'ok',
            interval: 20,
          },
          {
            name: 'db',
            type: 'port',
            hostname: 'db.test',
            port: 5432,
            active: false,
          },
          { name: 'job', type: 'push' },
          { name: 'old', type: 'http', url: 'https://u:p@a.test' },
          { name: 'Web', type: 'ping', hostname: 'a.test' },
        ],
      }),
      [],
    )
    expect(plan?.monitors).toMatchObject([
      { kind: 'http', contains: 'ok', interval_seconds: 60 },
      { kind: 'tcp', port: 5432, enabled: false },
    ])
    expect(plan?.skipped.map((s) => s.reason)).toEqual([
      'type',
      'credentials',
      'duplicate',
    ])
  })
  it('maps an UptimeRobot response and skips existing names', () => {
    const plan = planMonitorImport(
      JSON.stringify({
        monitors: [
          { friendly_name: 'a', type: 1, url: 'https://a.test', status: 2 },
          {
            friendly_name: 'b',
            type: 2,
            keyword_type: 1,
            url: 'https://b.test',
          },
        ],
      }),
      ['A'],
    )
    expect(plan?.skipped.map((s) => s.reason)).toEqual([
      'duplicate',
      'inverted',
    ])
  })
  it('rejects other files', () => {
    expect(planMonitorImport('{"x":1}', [])).toBeNull()
    expect(planMonitorImport('nope', [])).toBeNull()
  })
})
