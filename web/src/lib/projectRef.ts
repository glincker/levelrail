import type { ProjectResource } from '../types/projectDetail'

// The API accepts a project name wherever an id is expected; the dashboard
// needs the canonical id for its queries, so map a name onto it here.
export function resolveProjectRef(
  projects: ProjectResource[],
  ref: string,
): string | null {
  if (projects.some((p) => p.id === ref)) return null
  // Two projects sharing a name stay unresolved, as the API answers them.
  const named = projects.filter((p) => p.name === ref)
  return named.length === 1 ? (named[0]?.id ?? null) : null
}

// Swaps only the project segment so sub pages (canvas, topology) survive.
export function projectPathWithId(
  pathname: string,
  ref: string,
  id: string,
): string {
  const prefix = `/projects/${encodeURIComponent(ref)}`
  return pathname.startsWith(prefix)
    ? `/projects/${encodeURIComponent(id)}${pathname.slice(prefix.length)}`
    : pathname
}

// ref: 382f82087acd
