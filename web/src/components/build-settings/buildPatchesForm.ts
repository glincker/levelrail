// Pure helpers for the Dockerfile override and source patch editor.

export interface BuildPatch {
  name: string
  diff: string
}

export interface PatchDraft extends BuildPatch {
  key: number
}

export interface BuildPatchesPayload {
  dockerfile_override?: string
  patches?: BuildPatch[]
}

const encoder = new TextEncoder()

export function byteLength(text: string): number {
  return encoder.encode(text).length
}

export function toDrafts(patches: BuildPatch[] | undefined): PatchDraft[] {
  return (patches ?? []).map((p, i) => ({ ...p, key: i + 1 }))
}

export function moveItem<T>(list: T[], from: number, to: number): T[] {
  if (to < 0 || to >= list.length || from === to) return list
  const next = list.slice()
  const item = next.splice(from, 1)[0]
  if (item === undefined) return list
  next.splice(to, 0, item)
  return next
}

// Only changed fields go out, so the audit row names exactly what changed.
export function patchesPayload(
  override: string,
  drafts: PatchDraft[],
  stored: { dockerfile_override?: string; patches?: BuildPatch[] },
): BuildPatchesPayload {
  const out: BuildPatchesPayload = {}
  if (override !== (stored.dockerfile_override ?? ''))
    out.dockerfile_override = override
  const next = drafts.map((d) => ({ name: d.name.trim(), diff: d.diff }))
  const prev = stored.patches ?? []
  const same =
    next.length === prev.length &&
    next.every((p, i) => p.name === prev[i]?.name && p.diff === prev[i]?.diff)
  if (!same) out.patches = next
  return out
}

// ref: 7268d108cbb8
