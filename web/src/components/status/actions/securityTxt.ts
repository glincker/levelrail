export function isPgpSigned(content: string): boolean {
  return content.includes('-----BEGIN PGP SIGNED MESSAGE-----')
}

/** RFC 3339 without milliseconds, the form the server accepts. */
export function oneYearFrom(now: Date): string {
  const next = new Date(now)
  next.setUTCFullYear(next.getUTCFullYear() + 1)
  return next.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

/** Changes only the value of the Expires line. */
export function extendSecurityTxt(content: string, expires: string): string {
  return content.replace(/^([ \t]*expires[ \t]*:)[^\r\n]*/im, `$1 ${expires}`)
}

// ref: dbb94d70aa00
