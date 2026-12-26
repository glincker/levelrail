interface Member {
  name: string
  project_id?: string
}

// Projects matching by their own name or by an app or database inside them.
export function searchProjects<T extends { id: string; name: string }>(
  projects: T[],
  query: string,
  members: Member[],
): T[] {
  const q = query.trim().toLowerCase()
  if (!q) return projects
  const holding = new Set(
    members
      .filter((m) => m.name.toLowerCase().includes(q))
      .map((m) => m.project_id),
  )
  return projects.filter(
    (p) => p.name.toLowerCase().includes(q) || holding.has(p.id),
  )
}

// ref: db28f897c022
