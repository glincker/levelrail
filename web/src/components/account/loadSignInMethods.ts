import type { QueryClient } from '@tanstack/react-query'
import { ApiError } from '../../lib/apiError'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'

/** A sign-in link session gets 401 on these routes: report it so the rest of the page still renders. */
export async function loadSignInMethods(
  queryClient: QueryClient,
): Promise<{ userAccountRequired: boolean }> {
  try {
    await Promise.all([
      queryClient.ensureQueryData(twoFactorStatusQueryOptions()),
      queryClient.ensureQueryData(passkeysQueryOptions()),
    ])
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      return { userAccountRequired: true }
    }
    throw error
  }
  return { userAccountRequired: false }
}
