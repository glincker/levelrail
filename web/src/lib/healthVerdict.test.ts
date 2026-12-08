import { describe, expect, it } from 'vitest'
import { healthVerdict, type VerdictInput } from './healthVerdict'
import type { ReconcileCondition } from '../types/deploy'
import type { AppHealthExplain } from '../types/healthExplain'

const cond = (
  Status: ReconcileCondition['Status'],
  Reason = 'Ready',
): ReconcileCondition => ({
  Type: 'Ready',
  Status,
  Reason,
  Message: 'msg',
  LastTransitionTime: '2026-12-01T10:00:00Z',
})

const explain = (over: Partial<AppHealthExplain> = {}): AppHealthExplain => ({
  app_name: 'web',
  state: 'healthy',
  crashloop: false,
  next_step: { kind: 'none' },
  computed_at: '2026-12-01T12:00:00Z',
  last_deploy: {
    id: 'd-1',
    image: 'web:1',
    status: 'succeeded',
    started_at: '2026-12-01T09:00:00Z',
  },
  ...over,
})

describe('healthVerdict', () => {
  const cases: [string, VerdictInput, string, string | undefined][] = [
    [
      'asleep is neutral even with a bad condition',
      {
        conditions: [cond('False')],
        asleep: true,
        asleepSince: '2026-12-01T08:00:00Z',
      },
      'asleep',
      '2026-12-01T08:00:00Z',
    ],
    [
      'stopped is neutral',
      { conditions: [cond('Unknown', 'Suspended')] },
      'stopped',
      undefined,
    ],
    [
      'a failing probe with nothing serving is failing',
      {
        conditions: [cond('False')],
        explain: explain({
          state: 'failing',
          failing_check: {
            target: '/healthz',
            status_code: 503,
            since: '2026-12-01T11:00:00Z',
            last_probed: '2026-12-01T11:05:00Z',
          },
        }),
      },
      'failing',
      '2026-12-01T11:00:00Z',
    ],
    [
      'a failing probe behind a serving release is degraded',
      {
        conditions: [cond('True')],
        explain: explain({
          state: 'failing',
          failing_check: {
            target: '/healthz',
            status_code: 503,
            since: '2026-12-01T11:00:00Z',
            last_probed: '2026-12-01T11:05:00Z',
          },
        }),
      },
      'degraded',
      '2026-12-01T11:00:00Z',
    ],
    [
      'a failed deploy behind a serving release is degraded',
      {
        conditions: [cond('True')],
        explain: explain({
          state: 'failing',
          last_deploy: {
            id: 'd-2',
            image: 'web:2',
            status: 'failed',
            started_at: '2026-12-01T11:30:00Z',
          },
        }),
      },
      'degraded',
      '2026-12-01T11:30:00Z',
    ],
    [
      'healthy since the latest of deploy and wake',
      {
        conditions: [cond('True')],
        explain: explain(),
        timeline: [
          {
            id: '1',
            at: '2026-12-01T09:45:00Z',
            kind: 'woke',
            status: 'info',
            actor: 'x',
            title: 't',
          },
        ],
      },
      'healthy',
      '2026-12-01T09:45:00Z',
    ],
    ['no signals is unknown', { conditions: [] }, 'unknown', undefined],
  ]

  it.each(cases)('%s', (_name, input, state, since) => {
    const verdict = healthVerdict(input)
    expect(verdict.state).toBe(state)
    expect(verdict.since).toBe(since)
  })

  it('dates restarts from the first recorded one and says the period', () => {
    const verdict = healthVerdict({
      conditions: [cond('True')],
      explain: explain({ state: 'degraded', restarts: 2 }),
      restartTimes: ['2026-12-01T11:20:00Z', '2026-12-01T11:10:00Z'],
    })
    expect(verdict.since).toBe('2026-12-01T11:10:00Z')
    expect(verdict.facts[0]).toEqual({
      kind: 'restarts',
      count: 2,
      window: 'day',
    })
  })

  it('never reads the crash loop threshold as observed restarts', () => {
    const verdict = healthVerdict({
      conditions: [cond('True')],
      explain: explain(),
      status: { conditions: [], rollout_crash_loop_restarts: 2 },
    })
    expect(verdict.state).toBe('healthy')
    expect(verdict.facts.some((f) => f.kind === 'restarts')).toBe(false)
  })

  it('keeps at most three facts', () => {
    const verdict = healthVerdict({
      conditions: [cond('False')],
      explain: explain({
        state: 'failing',
        crashloop: true,
        restarts: 4,
        log_error: 'boom',
        failing_check: {
          target: '/healthz',
          since: '2026-12-01T11:00:00Z',
          last_probed: '2026-12-01T11:05:00Z',
        },
      }),
    })
    expect(verdict.facts.map((f) => f.kind)).toEqual([
      'probe',
      'crashloop',
      'restarts',
    ])
  })
})
