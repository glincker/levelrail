import { ApiError, readErrorMessage } from '../lib/apiError'
import type { LayoutPatch } from '../lib/canvasLayoutSave'
import type { CanvasPositions } from '../lib/infraCanvasLayout'

const endpoint = (projectId: string) =>
  `/api/v1/projects/${encodeURIComponent(projectId)}/canvas-layout?view=architecture`

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

function parsePositions(body: unknown): CanvasPositions {
  const raw =
    typeof body === 'object' && body !== null
      ? (body as { positions?: unknown }).positions
      : undefined
  const out: CanvasPositions = {}
  if (typeof raw !== 'object' || raw === null) return out
  for (const [id, p] of Object.entries(raw)) {
    const pt = p as { x?: unknown; y?: unknown } | null
    if (pt && Number.isFinite(pt.x) && Number.isFinite(pt.y)) {
      out[id] = { x: pt.x as number, y: pt.y as number }
    }
  }
  return out
}

export async function fetchCanvasLayout(
  projectId: string,
  signal?: AbortSignal,
): Promise<CanvasPositions> {
  const res = await fetch(endpoint(projectId), { cache: 'no-store', signal })
  if (!res.ok) return fail(res, 'load canvas layout')
  return parsePositions(await res.json())
}

export async function patchCanvasLayout(
  projectId: string,
  positions: LayoutPatch,
): Promise<void> {
  const res = await fetch(endpoint(projectId), {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ positions }),
  })
  if (!res.ok) await fail(res, 'save canvas layout')
}

export async function deleteCanvasLayout(projectId: string): Promise<void> {
  const res = await fetch(endpoint(projectId), { method: 'DELETE' })
  if (!res.ok) await fail(res, 'reset canvas layout')
}

// ref: 1e52c079d80e
