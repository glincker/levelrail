import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { UpgradePolicy } from '@/queries/upgradeSchedule'
import { ReleaseNotes } from '../ReleaseNotes'
import { releaseHighlights } from '../releaseHighlights'
import { formatWhen, holdReason, installPlan, viewerWhen } from './installPlan'

const now = Date.parse('2026-01-01T00:00:00Z')

const policy: UpgradePolicy = {
  mode: 'any',
  effective: 'any',
  window_cron: '0 3 * * *',
  window_duration_minutes: 60,
  timezone: 'UTC',
  min_release_age_days: 3,
  notify_channel_ids: [],
  paused: false,
  server_timezone: 'UTC',
  next_window: null,
  next_windows: [
    {
      start: '2026-01-02T03:00:00Z',
      end: '2026-01-02T04:00:00Z',
      source: 'policy',
      active: false,
    },
    {
      start: '2026-01-05T03:00:00Z',
      end: '2026-01-05T04:00:00Z',
      source: 'policy',
      active: false,
    },
  ],
}

const input = {
  policy,
  schedule: undefined,
  tag: 'v2.1.0',
  publishedAt: '2026-01-01T00:00:00Z',
  now,
}

describe('installPlan', () => {
  it('picks the first window after the minimum release age', () => {
    expect(installPlan(input)).toEqual({
      kind: 'ageWait',
      at: new Date('2026-01-05T03:00:00Z'),
      days: 3,
      windowed: true,
    })
  })

  it('says when automatic updates are off', () => {
    expect(
      installPlan({ ...input, policy: { ...policy, mode: 'off' } }),
    ).toEqual({ kind: 'off' })
  })

  it('gives the reason once instead of guessing a date', () => {
    const held = {
      ...policy,
      decision_tag: 'v2.1.0',
      decision: 'held: v2.1.0 has 1 breaking change(s)',
    }
    expect(installPlan({ ...input, policy: held })).toEqual({
      kind: 'held',
      reason: 'v2.1.0 has 1 breaking change(s)',
    })
    expect(holdReason('held: held: waiting')).toBe('waiting')
  })
})

describe('install time', () => {
  const at = new Date('2026-01-01T08:00:00Z')

  it('names the day and the zone of the server', () => {
    const evening = Date.parse('2026-01-01T02:00:00Z')
    expect(
      formatWhen(at, 'America/Chicago', evening, 'en-US').replace(/\s/g, ' '),
    ).toBe('tomorrow 2:00 AM CST')
  })

  it('adds the viewer clock only when it differs', () => {
    expect(viewerWhen(at, 'UTC', 'UTC', 'en-US')).toBeNull()
    expect(viewerWhen(at, 'UTC', 'Asia/Kolkata', 'en-US')).toContain('1:30')
  })
})

describe('ReleaseNotes', () => {
  it('renders tables and falls back when nothing renders', () => {
    const { rerender } = render(
      <ReleaseNotes markdown={'| Change |\n| --- |\n| Faster deploys |'} />,
    )
    expect(screen.getByText('Faster deploys')).toBeTruthy()
    rerender(
      <ReleaseNotes markdown="<details></details>" fallback={<p>none</p>} />,
    )
    expect(screen.getByText('none')).toBeTruthy()
  })

  it('picks short highlights without commit references', () => {
    const md =
      '### Features\n\n* **deploy:** faster builds ([#12](https://x.test/12)) ([abcdef1](https://x.test/c))\n* second\n* third'
    expect(releaseHighlights(md, 2)).toEqual([
      'Deploy: faster builds',
      'Second',
    ])
  })
})
