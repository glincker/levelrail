import { afterEach, describe, expect, it, vi } from 'vitest'
import { QueryClient } from '@tanstack/react-query'
import { startIdlePause, visibleInterval } from './idlePause'
import { liveMs, setChangeStreamHealthy, setStreamPolicy } from './pollTier'
import { pollUnlessMissing } from './pollUnlessMissing'
import { parsePing } from '../hooks/useChangesStream'
import {
  CHANGE_TOPIC_KEYS,
  invalidateChangeTopic,
} from '../queries/changeTopics'
import { inboxKeys } from '../queries/inbox'
import { buildQueueKeys } from '../queries/buildQueue'
import { buildKeys } from '../queries/buildCenter'
import { deployApprovalKeys } from '../queries/deployApprovals'
import { attentionFeedKeys } from '../queries/attentionFeed'
import { failedDeployKeys } from '../queries/failedDeploys'
import { pipelineOverviewKeys } from '../queries/pipelineOverview'
import { allBackupHistoryKeys } from '../queries/allBackupHistory'
import { backupCopyKeys } from '../queries/backupCopies'
import { certificatesKeys } from '../queries/certificates'

afterEach(() => {
  setChangeStreamHealthy(false)
  setStreamPolicy({ liveTopics: new Set(), fallbackMs: null })
  vi.useRealTimers()
})

describe('live list topics', () => {
  it('pins the new topics to the real key factories', () => {
    expect(CHANGE_TOPIC_KEYS.inbox).toContainEqual(inboxKeys.all)
    expect(CHANGE_TOPIC_KEYS.builds).toContainEqual(buildQueueKeys.all)
    expect(CHANGE_TOPIC_KEYS.builds).toContainEqual(buildKeys.all)
    expect(CHANGE_TOPIC_KEYS.deploys).toContainEqual(deployApprovalKeys.all)
    expect(CHANGE_TOPIC_KEYS.deploys).toContainEqual(attentionFeedKeys.all)
    expect(CHANGE_TOPIC_KEYS.deploys).toContainEqual([failedDeployKeys.all[0]])
    expect(CHANGE_TOPIC_KEYS.pipelines).toContainEqual(pipelineOverviewKeys.all)
    expect(CHANGE_TOPIC_KEYS.backups).toContainEqual(allBackupHistoryKeys.all)
    expect(CHANGE_TOPIC_KEYS.backups).toContainEqual(backupCopyKeys.all)
    expect(CHANGE_TOPIC_KEYS.certificates).toContainEqual(certificatesKeys.all)
  })

  it('invalidates the lists of a new topic', () => {
    const qc = new QueryClient()
    qc.setQueryData(inboxKeys.state(), {})
    qc.setQueryData(buildQueueKeys.all, {})
    invalidateChangeTopic(qc, 'inbox')
    expect(qc.getQueryState(inboxKeys.state())?.isInvalidated).toBe(true)
    expect(qc.getQueryState(buildQueueKeys.all)?.isInvalidated).toBe(false)
  })
})

describe('liveMs', () => {
  it('slows a covered poll to the announced fallback only while the stream is healthy', () => {
    setStreamPolicy({ liveTopics: new Set(['inbox']), fallbackMs: 120_000 })
    expect(liveMs(30_000, 'inbox')).toBe(30_000)
    setChangeStreamHealthy(true)
    expect(liveMs(30_000, 'inbox')).toBe(120_000)
    setChangeStreamHealthy(false)
    expect(liveMs(30_000, 'inbox')).toBe(30_000)
  })

  it('keeps the normal pace for a topic the caller is not nudged for', () => {
    setStreamPolicy({ liveTopics: new Set(['apps']), fallbackMs: 120_000 })
    setChangeStreamHealthy(true)
    expect(liveMs(30_000, 'deploys')).toBe(30_000)
  })

  it('never polls faster than the query asked for', () => {
    setStreamPolicy({ liveTopics: new Set(['inbox']), fallbackMs: 30_000 })
    setChangeStreamHealthy(true)
    expect(liveMs(60_000, 'inbox')).toBe(60_000)
  })

  it('threads the topic through pollUnlessMissing', () => {
    setStreamPolicy({ liveTopics: new Set(['deploys']), fallbackMs: 90_000 })
    setChangeStreamHealthy(true)
    const poll = pollUnlessMissing(30_000, 'deploys')
    expect(poll({ state: { error: null } })).toBe(90_000)
  })
})

describe('parsePing', () => {
  it('reads the announced policy and ignores junk', () => {
    expect(
      parsePing(
        '{"heartbeat_ms":20000,"live_topics":["apps","bogus","inbox"],"fallback_ms":120000,"idle_ms":0}',
      ),
    ).toEqual({
      heartbeatMs: 20_000,
      liveTopics: ['apps', 'inbox'],
      fallbackMs: 120_000,
      idleMs: 0,
    })
    expect(parsePing('nope')).toEqual({
      heartbeatMs: null,
      liveTopics: null,
      fallbackMs: null,
      idleMs: null,
    })
  })
})

describe('startIdlePause', () => {
  it('pauses polling after idle time and resumes on input', () => {
    vi.useFakeTimers()
    let t = 1_000
    const focus: (boolean | undefined)[] = []
    const stop = startIdlePause(() => 60_000, {
      now: () => t,
      setFocused: (f) => focus.push(f),
    })
    t += 30_000
    vi.advanceTimersByTime(15_000)
    expect(focus).toEqual([])
    t += 40_000
    vi.advanceTimersByTime(15_000)
    expect(focus).toEqual([false])
    window.dispatchEvent(new Event('pointermove'))
    expect(focus).toEqual([false, undefined])
    stop()
  })

  it('never pauses when the operator turned it off', () => {
    vi.useFakeTimers()
    let t = 0
    const focus: (boolean | undefined)[] = []
    const stop = startIdlePause(() => 0, {
      now: () => t,
      setFocused: (f) => focus.push(f),
    })
    t += 10_000_000
    vi.advanceTimersByTime(60_000)
    expect(focus).toEqual([])
    stop()
  })
})

describe('invalidateChangeTopic throttle', () => {
  it('refetches at once, then at most once per gap for a burst', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-01T00:00:00Z'))
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries')
    const perCall = CHANGE_TOPIC_KEYS.certificates.length
    invalidateChangeTopic(qc, 'certificates')
    expect(spy).toHaveBeenCalledTimes(perCall)
    for (let i = 0; i < 10; i++) invalidateChangeTopic(qc, 'certificates')
    expect(spy).toHaveBeenCalledTimes(perCall)
    vi.advanceTimersByTime(1_000)
    expect(spy).toHaveBeenCalledTimes(perCall * 2)
    vi.advanceTimersByTime(5_000)
    expect(spy).toHaveBeenCalledTimes(perCall * 2)
  })

  it('throttles each topic on its own', () => {
    const qc = new QueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries')
    invalidateChangeTopic(qc, 'inbox')
    invalidateChangeTopic(qc, 'builds')
    expect(spy).toHaveBeenCalledTimes(
      CHANGE_TOPIC_KEYS.inbox.length + CHANGE_TOPIC_KEYS.builds.length,
    )
  })
})

describe('visibleInterval', () => {
  it('keeps polling a visible tab and stops a hidden one', () => {
    const poll = visibleInterval(15_000)
    expect(poll()).toBe(15_000)
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    expect(poll()).toBe(false)
    vi.restoreAllMocks()
  })
})
