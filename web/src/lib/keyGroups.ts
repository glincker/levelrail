import type { AppKeyStatus } from '../queries/encryptionKeys'

const PLATFORM_PREFIX = '_cp/'

/** Splits keys into the platform's own keys and everything else, keeping input order. */
export function groupKeys(apps: AppKeyStatus[]) {
  return {
    platform: apps.filter((a) => a.app.startsWith(PLATFORM_PREFIX)),
    apps: apps.filter((a) => !a.app.startsWith(PLATFORM_PREFIX)),
  }
}
