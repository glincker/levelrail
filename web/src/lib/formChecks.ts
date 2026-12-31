// Early feedback that mirrors server validators; never stricter, the server stays the authority.

import { isValidImageRef } from './deployLink'
import { normalizeImageInput } from './imageInput'

const DATABASE_NAME = /^[a-z][a-z0-9-]*$/
const DATABASE_NAME_MAX = 63
const ROLE_NAME = /^[a-z][a-z0-9_]*$/
const ROLE_NAME_MIN = 3
const ROLE_NAME_MAX = 40
const FORM_NAME = /^[a-z0-9][a-z0-9_-]{0,62}$/
// internal/dbaccess/names.go reservedRoleNames.
const RESERVED_ROLES = new Set([
  'postgres',
  'public',
  'none',
  'root',
  'admin',
  'replicator',
  'rdsadmin',
  'current_user',
  'current_role',
  'session_user',
  'user',
])

export type NameProblem =
  | 'dbName.format'
  | 'dbName.canary'
  | 'dbName.same'
  | 'dbName.taken'
  | 'role.length'
  | 'role.format'
  | 'role.prefix'
  | 'role.reserved'
  | 'role.taken'
  | 'form.format'
  | 'form.taken'
  | 'tag.format'
  | 'bucket.format'
  | 'pipeline.format'
  | 'modelKey.format'
  | 'source.format'
  | 'image.format'
  | 'branch.format'
  | 'envKey.equals'
  | 'repoUrl.scheme'
  | 'host.url'
  | 'host.user'
  | 'host.port'
  | 'host.space'
  | 'sshUser.format'
  | 'cidr.format'

function shapeCheck(pattern: RegExp, problem: NameProblem) {
  return (name: string): NameProblem | null =>
    name === '' || pattern.test(name) ? null : problem
}

// validateTagName (internal/api/tags.go); pass the name trimmed and lowercased.
export const tagNameProblem = shapeCheck(
  /^[a-z0-9][a-z0-9._-]{0,31}(:[a-z0-9][a-z0-9._/-]{0,63})?$/,
  'tag.format',
)
// bucketNameRE (internal/api/storage_buckets.go).
export const bucketNameProblem = shapeCheck(
  /^[a-z0-9][a-z0-9-]{1,62}$/,
  'bucket.format',
)
// pipelineNameRe (internal/api/pipelines.go).
export const pipelineNameProblem = shapeCheck(
  /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/,
  'pipeline.format',
)
// keyNameRe (internal/models/keys.go); the server trims first.
export const modelKeyNameProblem = shapeCheck(
  /^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$/,
  'modelKey.format',
)
// sources.ValidName (internal/catalog/sources/ids.go); the server trims first.
export const sourceNameProblem = shapeCheck(
  /^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/,
  'source.format',
)

// validateImageReference (internal/api/deploys.go); pasted pull commands are accepted.
export function imageRefProblem(raw: string): NameProblem | null {
  const ref = normalizeImageInput(raw.trim())
  return ref === '' || isValidImageRef(ref) ? null : 'image.format'
}

// validBranchName (internal/api/git_source_commits.go); the server trims first.
export function branchNameProblem(raw: string): NameProblem | null {
  const b = raw.trim()
  if (b === '') return null
  const bad =
    b.length > 255 ||
    b.startsWith('-') ||
    b.includes('..') ||
    [...b].some((c) => c <= ' ' || c === '\u007f' || '~^:?*[\\'.includes(c))
  return bad ? 'branch.format' : null
}

// envrules.ValidateKeys: the one name shape no key policy ever allows.
export function envKeyProblem(key: string): NameProblem | null {
  return key.includes('=') ? 'envKey.equals' : null
}

// Git source handlers take http, https, ssh:// and the scp form host:path.
export function repoUrlProblem(raw: string): NameProblem | null {
  const url = raw.trim()
  if (url === '') return null
  const ok = url.includes('://')
    ? /^(https?|ssh):\/\//i.test(url)
    : /^[^/]+:/.test(url)
  return ok ? null : 'repoUrl.scheme'
}

// Mirrors validDatabaseName (internal/api/databases.go) for a copy of source.
export function databaseNameProblem(
  name: string,
  source: string,
  taken: readonly string[],
): NameProblem | null {
  if (name === '') return null
  if (name.length > DATABASE_NAME_MAX || !DATABASE_NAME.test(name))
    return 'dbName.format'
  if (name.endsWith('--canary')) return 'dbName.canary'
  if (name === source) return 'dbName.same'
  if (taken.includes(name)) return 'dbName.taken'
  return null
}

// Mirrors dbaccess.ValidateRoleName; adminRole is the database name, as the API passes it.
export function roleNameProblem(
  name: string,
  adminRole: string,
  taken: readonly string[],
): NameProblem | null {
  if (name === '') return null
  if (name.length < ROLE_NAME_MIN || name.length > ROLE_NAME_MAX)
    return 'role.length'
  if (!ROLE_NAME.test(name)) return 'role.format'
  if (name.startsWith('pg_') || name.startsWith('tmp_')) return 'role.prefix'
  if (RESERVED_ROLES.has(name) || name === adminRole) return 'role.reserved'
  if (taken.includes(name)) return 'role.taken'
  return null
}

// Mirrors forms.ValidateName and the per-app uniqueness conflict.
export function formNameProblem(
  name: string,
  taken: readonly string[],
): NameProblem | null {
  if (name === '') return null
  if (!FORM_NAME.test(name)) return 'form.format'
  if (taken.includes(name)) return 'form.taken'
  return null
}

// internal/api/identity_input.go bareHostProblem.
export function hostProblem(value: string): NameProblem | null {
  const host = value.trim()
  if (host.includes('/')) return 'host.url'
  if (host.includes('@')) return 'host.user'
  if (/\s/.test(host)) return 'host.space'
  if (host.startsWith('[') || host.split(':').length === 2) return 'host.port'
  return null
}

export function cidrProblem(value: string): NameProblem | null {
  const v = value.trim()
  return v === '' || /^[0-9a-fA-F:.]+\/\d{1,3}$/.test(v) ? null : 'cidr.format'
}

export function sshUserProblem(value: string): NameProblem | null {
  return /[\s:/]/.test(value.trim()) ? 'sshUser.format' : null
}

// ref: 2f7adeecb64d

// Mirrors internal/envrules/hints.go.
const URL_SCHEME = /^[A-Za-z][A-Za-z0-9+.-]*:\/\//
const DSN_LOOPBACK =
  /(^|[ ;])(host|server)=(localhost|127\.\d+\.\d+\.\d+)($|[ ;:,])/i
const AFTER_USERINFO = /^[A-Za-z0-9._,:[\]-]+($|[/?#])/
const BROKEN_PERCENT = /%(?![0-9A-Fa-f]{2})/
const SERVER_PLACEHOLDER =
  /^(change[_-]?me|replace[_-]?me|todo|fixme|(your|my)[_-](api[_-]?key|secret([_-]?key)?|token|password)([_-]here)?|<[A-Za-z0-9 _-]*(key|secret|token|password)[A-Za-z0-9 _-]*>)$/i
const CONNECTION_KEY =
  /_(HOST|HOSTNAME|ADDR|ADDRESS|URL|URI|DSN|ENDPOINT|SERVER)$/

export function isPlaceholderValue(value: string): boolean {
  return SERVER_PLACEHOLDER.test(value)
}

function isLoopbackHostport(hostport: string): boolean {
  const bracketed = /^\[(.*)\](:\d*)?$/.exec(hostport)?.[1]
  const single = /^([^:]*):\d*$/.exec(hostport)?.[1]
  const host = (bracketed ?? single ?? hostport).toLowerCase()
  return (
    host === 'localhost' || host === '::1' || /^127(\.\d{1,3}){3}$/.test(host)
  )
}

export function isLoopbackTarget(key: string, value: string): boolean {
  const name = key.toUpperCase()
  if (name.includes('BIND') || name.includes('LISTEN')) return false
  if (DSN_LOOPBACK.test(value)) return true
  const scheme = URL_SCHEME.exec(value)?.[0]
  if (scheme === undefined) {
    return CONNECTION_KEY.test(name) && isLoopbackHostport(value)
  }
  let rest = value.slice(scheme.length)
  const at = rest.lastIndexOf('@')
  if (at >= 0 && AFTER_USERINFO.test(rest.slice(at + 1)))
    rest = rest.slice(at + 1)
  return isLoopbackHostport(rest.split(/[/?#,]/)[0] ?? '')
}

/** A URL whose password needs percent-encoding, or null. encoded is absent when encoding would break a ${...} reference. */
export function unencodedUrl(value: string): { encoded?: string } | null {
  const scheme = URL_SCHEME.exec(value)?.[0]
  if (scheme === undefined || /[\r\n]/.test(value)) return null
  const rest = value.slice(scheme.length)
  const at = rest.lastIndexOf('@')
  if (at < 0 || !AFTER_USERINFO.test(rest.slice(at + 1))) return null
  const userinfo = rest.slice(0, at)
  const colon = userinfo.indexOf(':')
  if (colon < 0) return null
  const user = userinfo.slice(0, colon)
  const pass = userinfo.slice(colon + 1)
  // host:port/path?x=a@b is not userinfo.
  if (/[/?#]/.test(user) || /^\d+[/?#]/.test(pass)) return null
  if (!/[@#/? ]/.test(pass) && !BROKEN_PERCENT.test(pass)) return null
  if (pass.includes('${')) return {}
  const safe = pass
    .replace(/%(?![0-9A-Fa-f]{2})/g, '%25')
    .replace(/[@#/? ]/g, (c) => encodeURIComponent(c))
  return { encoded: `${scheme}${user}:${safe}${rest.slice(at)}` }
}
