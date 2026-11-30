import type { UserResource } from '../queries/users'

// locked_by is a user id; show the email when the user list has it, never invent a name.
export function lockActorLabel(
  lockedBy: string | undefined,
  users: readonly UserResource[] | undefined,
  fallback: string,
): string {
  if (!lockedBy) return fallback
  return users?.find((u) => u.id === lockedBy)?.email ?? lockedBy
}
