import { describe, expect, it, vi } from 'vitest'
import { runConnectionSteps } from './canvasApply'
import {
  queueAppAction,
  queueRemoval,
  removeOp,
  resolveConnectionSteps,
  type DraftOp,
} from './canvasDraft'
import { canvasQuickActions } from './canvasQuickActions'
import { isOp, pruneDraft } from './canvasDraftStorage'

const web = { kind: 'app' as const, label: 'web' }
const runner = () => ({
  connect: vi.fn(),
  disconnect: vi.fn(),
  template: vi.fn(),
  domain: vi.fn(),
  serviceRef: vi.fn(),
  restart: vi.fn().mockResolvedValue(undefined),
  redeploy: vi.fn().mockResolvedValue('applied'),
})

describe('canvasQuickActions draft actions', () => {
  it('offers restart and redeploy on an app only with the matching ability', () => {
    const keys = (can: (a: string) => boolean) =>
      canvasQuickActions(web, { can }).map((a) => a.key)
    expect(keys(() => true)).toEqual(['restart', 'redeploy', 'logs', 'scale'])
    // The server gates both restart and redeploy on the deploy ability.
    expect(keys((a) => a === 'deploy')).toEqual([
      'restart',
      'redeploy',
      'logs',
      'scale',
    ])
    expect(keys((a) => a === 'write')).toEqual(['logs', 'scale'])
    expect(keys(() => false)).toEqual(['logs', 'scale'])
  })
  it('gives a database none', () => {
    expect(
      canvasQuickActions({ kind: 'database' }, { can: () => true }).some(
        (a) => a.kind === 'draft',
      ),
    ).toBe(false)
  })
})

describe('queueAppAction', () => {
  it('adds one item and never duplicates it', () => {
    const once = queueAppAction([], web, 'restart-app', 'a')
    expect(once).toEqual([{ id: 'a', type: 'restart-app', app: 'web' }])
    expect(queueAppAction(once, web, 'restart-app', 'b')).toEqual(once)
    expect(queueAppAction(once, web, 'redeploy-app', 'c')).toHaveLength(2)
  })
  it('ignores draft, removed and non-app nodes', () => {
    expect(
      queueAppAction([], { ...web, draft: true }, 'restart-app', 'a'),
    ).toEqual([])
    expect(
      queueAppAction([], { ...web, removed: true }, 'restart-app', 'a'),
    ).toEqual([])
    expect(
      queueAppAction([], { kind: 'database', label: 'db' }, 'restart-app', 'a'),
    ).toEqual([])
  })
  it('drops queued actions when the app is removed in the same draft', () => {
    const ops = queueAppAction([], web, 'redeploy-app', 'a')
    const graph = { nodes: [{ id: 'app:web', ...web }], edges: [] }
    const next = queueRemoval(ops, graph, { id: 'app:web', ...web }, () => 'r')
    expect(next.map((o) => o.type)).toEqual(['remove-app'])
    const again = queueAppAction(next, web, 'restart-app', 'z')
    expect(again).toEqual(next)
  })
  it('removeOp takes only the chosen item', () => {
    const ops: DraftOp[] = [
      { id: 'a', type: 'restart-app', app: 'web' },
      { id: 'b', type: 'redeploy-app', app: 'web' },
    ]
    expect(removeOp(ops, 'a').map((o) => o.id)).toEqual(['b'])
  })
})

describe('apply path', () => {
  const ops: DraftOp[] = [
    { id: '1', type: 'redeploy-app', app: 'api' },
    { id: '2', type: 'restart-app', app: 'web' },
    { id: '3', type: 'route-domain', app: 'web', host: 'a.example.com' },
  ]
  it('resolves them after the other steps, in queue order', () => {
    const { steps } = resolveConnectionSteps(ops, {})
    expect(steps.map((s) => s.kind)).toEqual(['domain', 'redeploy', 'restart'])
  })
  it('queuing calls nothing; applying calls each mutation once in order', async () => {
    const r = runner()
    const { steps } = resolveConnectionSteps(ops, {})
    expect(r.restart).not.toHaveBeenCalled()
    const out = await runConnectionSteps(steps, r)
    expect(out.map((o) => o.status)).toEqual(['applied', 'applied', 'applied'])
    expect(r.redeploy.mock.calls).toEqual([['api']])
    expect(r.restart.mock.calls).toEqual([['web']])
  })
  it('shows a refusal per item and skips the rest', async () => {
    const r = runner()
    r.redeploy.mockRejectedValue(new Error('environment is frozen'))
    const { steps } = resolveConnectionSteps(ops, {})
    const out = await runConnectionSteps(steps, r)
    expect(out.map((o) => o.status)).toEqual(['applied', 'failed', 'skipped'])
    expect(out[1]?.error).toBe('environment is frozen')
    expect(r.restart).not.toHaveBeenCalled()
  })
  it('reports a pending approval as pending and keeps going', async () => {
    const r = runner()
    r.redeploy.mockResolvedValue('pending')
    const { steps } = resolveConnectionSteps(ops, {})
    const out = await runConnectionSteps(steps, r)
    expect(out.map((o) => o.status)).toEqual(['applied', 'pending', 'applied'])
  })
})

describe('draft storage', () => {
  it('accepts both ops and prunes ones whose app is gone', () => {
    const a: DraftOp = { id: '1', type: 'restart-app', app: 'web' }
    expect(isOp(a)).toBe(true)
    expect(isOp({ id: '1', type: 'redeploy-app' })).toBe(false)
    const live = { nodes: [{ id: 'app:web', ...web }], edges: [] }
    const keep = pruneDraft({ ops: [a], placements: {} }, live)
    expect(keep.ops).toHaveLength(1)
    const gone = pruneDraft(
      { ops: [a], placements: {} },
      { nodes: [], edges: [] },
    )
    expect(gone.ops).toHaveLength(0)
  })
})
