export const showRevokedTokens = (revokedCount: number): boolean =>
  revokedCount > 0

export const showHeartbeat = (channelCount: number): boolean => channelCount > 0

// Hidden while loading so nothing flashes in and out.
export function showRegistryExtras(input: {
  loading: boolean
  credentialCount: number
  builtInEnabled: boolean
  packageRegistryCount: number
}): boolean {
  if (input.loading) return false
  return (
    input.credentialCount > 0 ||
    input.builtInEnabled ||
    input.packageRegistryCount > 0
  )
}
