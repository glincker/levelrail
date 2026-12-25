const SETUP_HASH_KEY = 'setup'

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
