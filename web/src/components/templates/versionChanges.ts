// Planner versions are "service=image" pairs joined by commas.
function parse(version: string): Map<string, string> {
  const out = new Map<string, string>()
  for (const part of version.split(',')) {
    const eq = part.indexOf('=')
    if (eq > 0) out.set(part.slice(0, eq), part.slice(eq + 1))
  }
  return out
}

/** The image moves between two template versions, empty when no image changed. */
export function versionChanges(from: string, to: string): string {
  const before = parse(from)
  const moves: string[] = []
  for (const [service, image] of parse(to)) {
    const old = before.get(service)
    if (old !== image) moves.push(old ? `${old} -> ${image}` : image)
  }
  return moves.join(', ')
}

// ref: 0947986c8c03
