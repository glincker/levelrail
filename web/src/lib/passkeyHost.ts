export type PasskeyBlock =
  'no_url' | 'ip_address' | 'invalid' | 'other_host' | 'insecure'

export interface PasskeyHostOptions {
  passkeys?: boolean
  passkey_rp_id?: string
  passkey_off_reason?: string
}

/** Why passkeys cannot work on this page, or null when they can (or it is not known yet). */
export function passkeyBlock(
  options: PasskeyHostOptions | undefined,
  hostname: string,
  secure: boolean,
): PasskeyBlock | null {
  if (!options) return null
  if (options.passkeys === false) {
    return options.passkey_off_reason === 'ip_address' ||
      options.passkey_off_reason === 'invalid'
      ? options.passkey_off_reason
      : 'no_url'
  }
  const host = hostname.toLowerCase()
  const rpId = options.passkey_rp_id?.toLowerCase()
  if (rpId && host !== rpId && !host.endsWith(`.${rpId}`)) return 'other_host'
  return secure ? null : 'insecure'
}
