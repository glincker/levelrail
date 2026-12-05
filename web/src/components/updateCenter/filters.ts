import {
  UPDATE_CLASSES,
  UPDATE_RISKS,
  type UpdateClass,
  type UpdateClassId,
  type UpdateRisk,
  type UpdateStatus,
} from '../../queries/updateCenter'

export interface UpdateCenterSearch {
  class?: UpdateClassId
  risk?: UpdateRisk
}

export function parseUpdateCenterSearch(
  search: Record<string, unknown>,
): UpdateCenterSearch {
  const cls = UPDATE_CLASSES.find((c) => c === search.class)
  const risk = UPDATE_RISKS.find((r) => r === search.risk)
  return { ...(cls ? { class: cls } : {}), ...(risk ? { risk } : {}) }
}

// A risk filter narrows to classes with a matching item; otherwise unchecked classes stay visible.
export function filterClasses(
  classes: UpdateClass[],
  { class: cls, risk }: UpdateCenterSearch,
): UpdateClass[] {
  const scoped = cls ? classes.filter((c) => c.class === cls) : classes
  if (!risk) return scoped
  return scoped
    .map((c) => ({ ...c, items: c.items.filter((i) => i.risk === risk) }))
    .filter((c) => c.items.length > 0)
}

// Guard against ever painting a class with unchecked things as current.
export function shownStatus(c: UpdateClass): UpdateStatus {
  return c.status === 'up_to_date' && c.unknown > 0 ? 'unknown' : c.status
}

// ref: 089fe840ed31
