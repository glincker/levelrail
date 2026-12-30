// Warnings for one env value while it is typed. Advisory only: the server stays the authority.

import {
  isLoopbackTarget,
  isPlaceholderValue,
  unencodedUrl,
} from './formChecks'

export type EnvValueCode =
  | 'quotes'
  | 'whitespace'
  | 'url_unencoded'
  | 'localhost'
  | 'port'
  | 'placeholder'

export interface EnvValueWarningInfo {
  code: EnvValueCode
  /** Present when one click can fix it. */
  cleaned?: string
}

const SERVICE_KEY = /(_URL|_HOST)$/
// Binding addresses and browser-facing origins are often loopback on purpose.
const LOCAL_OK_KEY = /LISTEN|BIND|ORIGIN|CALLBACK|REDIRECT/
const LOCAL_HOSTS = new Set(['localhost', '127.0.0.1', '0.0.0.0'])
// A whole ${NAME} counts: nothing expands it in a value set here.
const PLACEHOLDER =
  /change[_-]?me|replace[_-]?(me|with)|your[_-]?key|^your[_-].*[_-]here$|^x{3,}$|^<[^<>]+>$|^\$\{[A-Za-z_]\w*\}$/i

function hostOf(value: string): string {
  const afterScheme = value.replace(/^[a-z][a-z0-9+.-]*:\/\//i, '')
  const authority = afterScheme.split(/[/?#]/)[0] ?? ''
  const host = authority.slice(authority.lastIndexOf('@') + 1)
  return host.replace(/:\d*$/, '').toLowerCase()
}

function unquote(value: string): string {
  const first = value[0]
  if (value.length < 2 || (first !== '"' && first !== "'")) return value
  return value.endsWith(first) ? value.slice(1, -1) : value
}

// A multi line value may end with one newline; only its edge spaces are suspect.
function tidyEdges(value: string): string {
  const final = /\r?\n$/.exec(value)?.[0] ?? ''
  const body = value.slice(0, value.length - final.length)
  if (!body.includes('\n')) return value.trim()
  return body.replace(/^[ \t]+|[ \t]+$/g, '') + final
}

/** checkEnvValue returns the most useful warning for one row, or null. */
export function checkEnvValue(
  key: string,
  value: string,
  appPort?: number,
): EnvValueWarningInfo | null {
  // Keys and certificates carry their line breaks on purpose.
  if (value === '' || value.includes('-----BEGIN')) return null
  const start = value.length - value.trimStart().length
  const end = value.trimEnd().length
  const trimmed = value.slice(start, end)
  const unquoted = unquote(trimmed)
  // Only the quotes go: each clean up changes exactly what its message names.
  if (unquoted !== trimmed)
    return {
      code: 'quotes',
      cleaned: value.slice(0, start) + unquoted + value.slice(end),
    }
  const tidy = tidyEdges(value)
  if (tidy !== value) return { code: 'whitespace', cleaned: tidy }
  const url = unencodedUrl(value)
  if (url) return { code: 'url_unencoded', cleaned: url.encoded }
  const name = key.trim().toUpperCase()
  if (
    !LOCAL_OK_KEY.test(name) &&
    ((SERVICE_KEY.test(name) && LOCAL_HOSTS.has(hostOf(value))) ||
      isLoopbackTarget(name, value))
  )
    return { code: 'localhost' }
  if (
    name === 'PORT' &&
    appPort &&
    /^\d+$/.test(value) &&
    Number(value) !== appPort
  )
    return { code: 'port' }
  if (PLACEHOLDER.test(trimmed) || isPlaceholderValue(value))
    return { code: 'placeholder' }
  return null
}

// ref: 148a69d65c3b
