const SETUP_HASH_KEY = 'setup'
const STORAGE_KEY = 'levelrail.setupToken'

/** setupTokenFromHash reads the installer's #setup=<token> fragment, which never reaches the server, logs or referrers. */
export function setupTokenFromHash(hash: string): string | undefined {
  const token = new URLSearchParams(hash.replace(/^#/, '')).get(SETUP_HASH_KEY)
  return token ? token : undefined
}

/** setupTokenFromLink finds the token in pasted text that holds a whole setup link; plain tokens give undefined. */
export function setupTokenFromLink(text: string): string | undefined {
  const hash = /#\S+/.exec(text)?.[0]
  return hash ? setupTokenFromHash(hash) : undefined
}

/** rememberSetupToken keeps the token for reloads of this tab only, until the first account exists. */
export function rememberSetupToken(token: string): void {
  try {
    window.sessionStorage.setItem(STORAGE_KEY, token)
  } catch {
    // Storage can be blocked; a reload then needs the link again.
  }
}

export function rememberedSetupToken(): string | undefined {
  try {
    return window.sessionStorage.getItem(STORAGE_KEY) ?? undefined
  } catch {
    return undefined
  }
}

export function forgetSetupToken(): void {
  try {
    window.sessionStorage.removeItem(STORAGE_KEY)
  } catch {
    // Nothing was stored either.
  }
}
