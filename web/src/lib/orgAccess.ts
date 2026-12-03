import type { TeamRole } from '../queries/teams'

export interface OrgAccess {
  canEdit: boolean
  canDelete: boolean
  canManageMembers: boolean
  canFileProjects: boolean
  canSeeVariables: boolean
  canWriteSecrets: boolean
}

// Mirrors the server model (team roles owner, admin, developer, viewer, plus
// root); the API enforces, this only decides what to show.
export function orgAccess(
  role: TeamRole | '' | undefined,
  root: boolean,
  isDefault: boolean,
): OrgAccess {
  const manage = root || role === 'owner' || role === 'admin'
  const write = manage || role === 'developer'
  return {
    canEdit: manage,
    canDelete: manage && !isDefault,
    canManageMembers: manage,
    canFileProjects: write,
    canSeeVariables: write,
    canWriteSecrets: manage,
  }
}
