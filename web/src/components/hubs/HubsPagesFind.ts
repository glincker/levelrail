import { useEffect, useState } from 'react'

export interface ScopeKeys {
  id: string
  name: string
  // null until loaded (or on failure), so gaps are never guessed.
  keys: ReadonlyMap<string, boolean> | null
}

export interface KeyRow {
  key: string
  secret: boolean
  project: boolean
  organization: boolean
  cells: { id: string; name: string; state: 'set' | 'missing' | 'inherited' }[]
  gaps: number
}

// A key is a gap only when some environment has it, another lacks it, and no
// wider scope would supply it there.
export function compareKeys(
  organization: ScopeKeys | null,
  project: ScopeKeys,
  environments: ScopeKeys[],
): KeyRow[] {
  const scopes = [organization, project, ...environments].filter(
    (s): s is ScopeKeys => s !== null,
  )
  const complete = scopes.every((s) => s.keys !== null)
  const names = new Set(scopes.flatMap((s) => [...(s.keys?.keys() ?? [])]))
  return [...names].sort().map((key) => {
    const inProject = project.keys?.has(key) ?? false
    const inOrg = organization?.keys?.has(key) ?? false
    const inherited = inProject || inOrg
    const anyEnv = environments.some((e) => e.keys?.has(key))
    const cells = environments.flatMap<KeyRow['cells'][number]>((e) => {
      if (e.keys?.has(key))
        return [{ id: e.id, name: e.name, state: 'set' as const }]
      if (inherited)
        return [{ id: e.id, name: e.name, state: 'inherited' as const }]
      if (complete && anyEnv)
        return [{ id: e.id, name: e.name, state: 'missing' as const }]
      return []
    })
    return {
      key,
      secret: scopes.some((s) => s.keys?.get(key) === true),
      project: inProject,
      organization: inOrg,
      cells,
      gaps: cells.filter((c) => c.state === 'missing').length,
    }
  })
}

export function matches(query: string, ...fields: string[]): boolean {
  const q = query.trim().toLowerCase()
  return q === '' || fields.some((f) => f.toLowerCase().includes(q))
}

// Rows mount after their data, so the browser's own fragment jump misses them.
export function useHashTarget(id: string) {
  const [node, setNode] = useState<HTMLElement | null>(null)
  const [active, setActive] = useState(false)
  useEffect(() => {
    if (!node) return
    const check = () => {
      const hit = window.location.hash === `#${id}`
      setActive(hit)
      if (!hit) return
      node.scrollIntoView?.({ block: 'center' })
      node.focus({ preventScroll: true })
    }
    check()
    window.addEventListener('hashchange', check)
    return () => {
      window.removeEventListener('hashchange', check)
    }
  }, [id, node])
  return { attach: setNode, active }
}

// ref: fa8e530abfcf
