// Which nodes newly failed or recovered between two health snapshots, for the screen reader note.
export interface HealthChange {
  failed: string[]
  recovered: string[]
}

export const ANNOUNCE_MS = Number(
  import.meta.env.VITE_CANVAS_ANNOUNCE_MS ?? 5000,
)

export function healthChange(
  prev: ReadonlyMap<string, string>,
  next: ReadonlyMap<string, string>,
  labels: ReadonlyMap<string, string>,
): HealthChange {
  const failed: string[] = []
  const recovered: string[] = []
  for (const [id, h] of next) {
    const was = prev.get(id)
    if (was === undefined || was === h) continue
    const name = labels.get(id) ?? id
    if (h === 'failed') failed.push(name)
    else if (was === 'failed') recovered.push(name)
  }
  return { failed, recovered }
}

// ref: e0f6fe978f2c
