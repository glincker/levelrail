import { ApiError } from '../../lib/apiError'
import { apiRequest } from '../../lib/apiRequest'
import { fetchMovePreview } from '../../queries/nodeMoves'
import type { NodeDrain, NodeMove, NodeMoveKind } from '../../types/nodeMoves'

// Mirrors checkUndrainItem in cmd/levelrail-cli/nodes_undrain.go.

export type SkipCause = 'deleted' | 'alreadyBack' | 'movedAgain' | 'refused'

export interface BringBackItem {
  kind: NodeMoveKind
  name: string
  from: string
  to: string
  stateful: boolean
  drainMoveId: string
  skip?: SkipCause
  // The server's refusal, shown as is.
  detail?: string
}

/** What the drain moved away, databases first so apps can reach theirs on arrival. */
export function drainedItems(drain: NodeDrain): BringBackItem[] {
  const rank = (m: NodeMove) => (m.kind === 'database' ? 0 : 1)
  return drain.moves
    .filter((m) => m.status === 'succeeded')
    .sort((a, b) => rank(a) - rank(b))
    .map((m) => ({
      kind: m.kind,
      name: m.resource,
      from: m.to_node_id,
      to: drain.node_id,
      stateful: m.stateful,
      drainMoveId: m.id,
    }))
}

async function latestMoveId(kind: NodeMoveKind, name: string) {
  const query = new URLSearchParams({
    kind,
    resource: name,
    status: 'succeeded',
  })
  const moves = await apiRequest<NodeMove[] | null>(
    `/api/v1/node-moves?${query.toString()}`,
    { fallbackMessage: 'list moves failed' },
  )
  return moves?.[0]?.id
}

/** Marks an item skipped unless it is still where the drain put it and can move back. */
export async function checkItem(
  item: BringBackItem,
  cordoned: boolean,
): Promise<BringBackItem> {
  const skip = (cause: SkipCause, detail?: string): BringBackItem => ({
    ...item,
    skip: cause,
    detail,
  })
  let preview
  try {
    preview = await fetchMovePreview(item.kind, item.name, item.to)
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return skip('deleted')
    throw err
  }
  if (preview.from_node_id === preview.to_node_id) return skip('alreadyBack')
  if (preview.from_node_id !== item.from) return skip('movedAgain')
  const latest = await latestMoveId(item.kind, item.name)
  if (latest && latest !== item.drainMoveId) return skip('movedAgain')
  // Reopening the server removes the cordon refusal.
  const reopenFixes = cordoned && preview.refusal?.endsWith(' is cordoned')
  if (!preview.allowed && !reopenFixes) return skip('refused', preview.refusal)
  return { ...item, skip: undefined, detail: undefined }
}

// ref: 4f88f1d19a89
