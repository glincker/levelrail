import type { ProjectGroup } from '../../queries/projectGroups'

// Groups belong to one project, so a cross-project filter matches by name.
export function groupNames(
  byProject: Record<string, ProjectGroup[]>,
): string[] {
  const seen = new Set<string>()
  for (const groups of Object.values(byProject)) {
    for (const g of groups) seen.add(g.name)
  }
  return [...seen].sort((a, b) => a.localeCompare(b))
}

// Keeps projects that have a group with this name and at least one member.
export function filterByGroup<T extends { id: string }>(
  projects: T[],
  byProject: Record<string, ProjectGroup[]>,
  name: string,
): T[] {
  if (!name) return projects
  return projects.filter((p) =>
    (byProject[p.id] ?? []).some(
      (g) => g.name === name && g.members.length > 0,
    ),
  )
}

// ref: e745227c6e5c
