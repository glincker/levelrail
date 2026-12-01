export const SELF_AVATAR_URL = '/api/v1/account/avatar'

// Ids that answered 404 or failed, so a list re-render never repeats the request.
export const misses = new Set<string>()

export function avatarUrlFor(userId: string): string {
  return `/api/v1/users/${encodeURIComponent(userId)}/avatar`
}

export function forgetAvatarMiss(url: string): void {
  misses.delete(url)
}
