import { describe, expect, it } from 'vitest'
import type {
  ProjectTopologyEdge,
  ProjectTopologyNode,
} from '../types/projectTopology'
import type { DeployAttempt } from '../types/deployAttempt'
import {
  connectEnvVar,
  deployState,
  failingPath,
  stripVisible,
  suggestHost,
} from './canvasFlows'

const node = (id: string, kind: string): ProjectTopologyNode =>
  ({ id, kind, label: id }) as ProjectTopologyNode
const edge = (from: string, to: string, kind: string): ProjectTopologyEdge =>
  ({ from, to, kind }) as ProjectTopologyEdge

describe('canvasFlows', () => {
  it('names the env var a connect will add by engine', () => {
    expect(connectEnvVar('valkey')).toBe('VALKEY_URL')
    expect(connectEnvVar(undefined)).toBe('DATABASE_URL')
  })

  it('marks a failing app and the domains routing to it', () => {
    const out = failingPath(
      [node('a', 'app'), node('d', 'domain'), node('b', 'app')],
      [edge('d', 'a', 'routing'), edge('a', 'b', 'connection')],
      (n) => n.id === 'a',
    )
    expect([...out].sort()).toEqual(['a', 'd'])
  })

  it('suggests a host under the suffix the project already uses', () => {
    expect(suggestHost('Wiki', ['www.acme.dev'])).toBe('wiki.acme.dev')
  })
})

describe('deployState approval and last deploy', () => {
  it('flags a held deploy and keeps the last good time', () => {
    const rows = [
      {
        id: 'b',
        status: 'awaiting_approval',
        started_at: '2026-12-02T00:00:00Z',
      },
      {
        id: 'a',
        status: 'succeeded',
        started_at: '2026-12-01T00:00:00Z',
        finished_at: '2026-12-01T00:05:00Z',
      },
    ] as DeployAttempt[]
    const s = deployState(rows)
    expect(s?.awaitingApproval).toBe(true)
    expect(s?.lastDeployAt).toBe('2026-12-01T00:05:00Z')
  })

  it('carries the first line of a failed build cause', () => {
    const rows = [
      {
        id: 'c',
        status: 'failed',
        started_at: '2026-12-03T00:00:00Z',
        error: 'exit 1',
        failure: { cause: '\nnpm ci: lockfile out of date\nmore detail' },
      },
    ] as unknown as DeployAttempt[]
    expect(deployState(rows)?.cause).toBe('npm ci: lockfile out of date')
    expect(
      deployState([{ ...rows[0], failure: undefined } as DeployAttempt])?.cause,
    ).toBe('exit 1')
  })
})

describe('stripVisible', () => {
  it('draws no strip for a quiet success, so no foot is added', () => {
    expect(stripVisible(undefined)).toBe(false)
    expect(
      stripVisible({
        failed: false,
        awaitingApproval: false,
        lastDeployAt: '2026-12-01T00:00:00Z',
      }),
    ).toBe(false)
  })
  it('draws for running, failed or held deploys', () => {
    expect(
      stripVisible({ failed: false, awaitingApproval: false, runningId: 'a' }),
    ).toBe(true)
    expect(stripVisible({ failed: true, awaitingApproval: false })).toBe(true)
    expect(stripVisible({ failed: false, awaitingApproval: true })).toBe(true)
  })
})
