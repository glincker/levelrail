import type { ProjectGroup } from '../queries/projectGroups'

export interface GroupJump {
  key: string
  label: string
  keywords: string
  group: string
}

// One wall filter per group name already in cache. Projects themselves come
// from the server search, so they are not listed again here.
export function groupJumps(
  groupsByProject: Record<string, ProjectGroup[]>,
  label: string,
): GroupJump[] {
  const names = new Set<string>()
  for (const groups of Object.values(groupsByProject)) {
    for (const g of groups) names.add(g.name)
  }
  return [...names]
    .sort((a, b) => a.localeCompare(b))
    .map((name) => ({
      key: `project-group-${name}`,
      label: `${label}: ${name}`,
      keywords: `group projects ${name}`,
      group: name,
    }))
}

// ref: 715a3b36f35a
