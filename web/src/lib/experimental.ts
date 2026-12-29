import { redirect } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { devModeQueryOptions } from '../queries/devMode'
import { safeReturnPath } from './connectionState'

// One check for return targets: same origin, no backslash or control characters.
export { safeReturnPath }

export type ExperimentalFeature =
  | 'ai-chat'
  | 'ai-models'
  | 'load-balancer'
  | 'iac'
  | 'access-roles'
  | 'global-environments'
  | 'resource-advisor'
  | 'cli-console'
  | 'mobile-api'
  | 'saml-scim'
  | 'plugins'
  | 'git-push'
  | 'canvas'
  | 'mail'

// Modules are removed from navigation when off, not shown locked.
export function isModuleOff(
  feature: ExperimentalFeature | undefined,
  enabled: readonly string[],
): boolean {
  return feature === 'mail' && !enabled.includes(feature)
}

export const BETA_FEATURES_PATH = '/settings/beta-features'

// A type alias, not an interface: router search params need the implicit index signature.
export type BetaFeaturesSearch = { feature?: string; from?: string }

export function isFeatureVisible(
  feature: ExperimentalFeature | undefined,
  enabled: readonly string[],
): boolean {
  return feature === undefined || enabled.includes(feature)
}

// A gated destination that is switched off: shown, but leads to Beta features.
export function isFeatureLocked(
  feature: ExperimentalFeature | undefined,
  enabled: readonly string[],
): feature is ExperimentalFeature {
  return feature !== undefined && !enabled.includes(feature)
}

export function filterByFeature<T extends { feature?: ExperimentalFeature }>(
  items: readonly T[],
  enabled: readonly string[],
): T[] {
  return items.filter((i) => isFeatureVisible(i.feature, enabled))
}

export function lockedSearch(
  feature: ExperimentalFeature,
  from?: string,
): BetaFeaturesSearch {
  const back = safeReturnPath(from)
  return back ? { feature, from: back } : { feature }
}

// Route guard: sends the visitor to the Beta features page for this feature
// when it is switched off, before any loader for the gated page fires a
// request that would 404.
export async function requireExperimental(
  queryClient: QueryClient,
  feature: ExperimentalFeature,
  from?: string,
): Promise<void> {
  const status = await queryClient.ensureQueryData(devModeQueryOptions())
  if (!isFeatureVisible(feature, status.experimental)) {
    // eslint-disable-next-line @typescript-eslint/only-throw-error
    throw redirect({
      to: BETA_FEATURES_PATH,
      search: lockedSearch(feature, from),
    })
  }
}
