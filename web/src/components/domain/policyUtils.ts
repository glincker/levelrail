export function moveItem<T>(list: T[], from: number, to: number): T[] {
  if (to < 0 || to >= list.length) return list
  const next = [...list]
  const [item] = next.splice(from, 1)
  next.splice(to, 0, item as T)
  return next
}

// parseShadowWarning reads the zero based rule indexes out of the server's
// "forwarder N (...) never matches: forwarder M (...)" note.
export function parseShadowWarning(
  warning: string,
  count: number,
): { later: number; earlier: number } | null {
  const m = /^forwarder (\d+) \(.*\) never matches: forwarder (\d+) \(/.exec(
    warning,
  )
  if (!m) return null
  const later = Number(m[1]) - 1
  const earlier = Number(m[2]) - 1
  if (earlier < 0 || earlier >= later || later >= count) return null
  return { later, earlier }
}

export function splitList(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}
