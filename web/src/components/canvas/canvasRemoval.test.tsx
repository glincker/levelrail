import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import {
  effectiveGraph,
  queueRemoval,
  removalSteps,
  removeOp,
  type DraftOp,
} from '../../lib/canvasDraft'
import { pruneDraft } from '../../lib/canvasDraftStorage'
import { unqueuedDeletes, unqueuedRemovals } from '../../lib/canvasApply'
import type { IacPlan } from '../../queries/iac'
import { CanvasReviewDialog } from './CanvasReviewDialog'

const live = {
  nodes: [
    { id: 'app:web', kind: 'app' as const, label: 'web' },
    { id: 'database:main', kind: 'database' as const, label: 'main' },
  ],
  edges: [
    {
      from: 'app:web',
      to: 'database:main',
      kind: 'database_binding' as const,
    },
  ],
}
const [liveApp, liveDb] = live.nodes
if (!liveApp || !liveDb) throw new Error('fixture needs two nodes')
let n = 0
const nextId = () => `op-${++n}`

describe('queueRemoval', () => {
  it('queues the removal with a disconnect per connection, and undo drops both', () => {
    const ops = queueRemoval([], live, liveDb, nextId)
    expect(ops.map((o) => o.type)).toEqual(['remove-database', 'disconnect'])
    const shown = effectiveGraph(live, ops)
    expect(shown.nodes.find((x) => x.id === 'database:main')?.removed).toBe(
      true,
    )
    expect(shown.edges).toHaveLength(0)
    expect(removeOp(ops, ops[0]?.id ?? '')).toEqual([])
  })

  it('ignores draft nodes and survives persistence only for live items', () => {
    expect(queueRemoval([], live, { ...liveApp, draft: true }, nextId)).toEqual(
      [],
    )
    const ops: DraftOp[] = [{ id: 'a', type: 'remove-app', name: 'gone' }]
    expect(pruneDraft({ ops, placements: {} }, live).ops).toEqual([])
    const kept: DraftOp[] = [{ id: 'b', type: 'remove-app', name: 'web' }]
    expect(pruneDraft({ ops: kept, placements: {} }, live).ops).toEqual(kept)
  })
})

describe('plan guard', () => {
  const plan = (changes: IacPlan['changes']): IacPlan => ({
    changes,
    hash: 'h',
    summary: {
      create: 0,
      update: 0,
      delete: changes.length,
      noop: 0,
      error: 0,
    },
  })
  it('refuses deletes nobody queued', () => {
    const queued = removalSteps([{ id: '1', type: 'remove-app', name: 'web' }])
    expect(
      unqueuedDeletes(
        plan([
          { kind: 'App', name: 'web', action: 'delete' },
          { kind: 'App', name: 'api', action: 'delete' },
          { kind: 'Database', name: 'web', action: 'delete' },
        ]),
        queued,
      ),
    ).toEqual(['App/api', 'Database/web'])
    expect(
      unqueuedRemovals([{ kind: 'app', name: 'api' }], queued),
    ).toHaveLength(1)
  })
})

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en } },
  interpolation: { escapeValue: false },
})

describe('CanvasReviewDialog removals', () => {
  it('keeps Apply disabled until the database name is typed', async () => {
    const onApply = vi.fn()
    render(
      <I18nextProvider i18n={i18n}>
        <CanvasReviewDialog
          open
          hasServerPlan={false}
          plan={null}
          planning={false}
          planError={null}
          applyError={null}
          guardError={null}
          removals={[
            {
              step: { kind: 'database', name: 'main' },
              hasData: true,
              volumes: 0,
              domains: 0,
              loading: false,
            },
          ]}
          applying={false}
          outcome={null}
          resolved={{ steps: [], unsupported: [] }}
          lookupsLoading={false}
          onClose={vi.fn()}
          onRetry={vi.fn()}
          onApply={onApply}
        />
      </I18nextProvider>,
    )
    const apply = screen.getByRole('button', { name: 'Apply' })
    expect((apply as HTMLButtonElement).disabled).toBe(true)
    await userEvent.type(screen.getByLabelText('Type main to confirm'), 'main')
    expect((apply as HTMLButtonElement).disabled).toBe(false)
  })
})
