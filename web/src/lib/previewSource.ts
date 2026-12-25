import type { AppGroup } from '../types/appGroup'
import type { GitSourceResource } from '../types/gitSource'
import type { SiteFile } from './zipSite'

// Mirrors secretFilePatterns in internal/sourceupload/secretfiles.go: a folder picked in the
// browser has no ignore rules, so these never leave the computer.
const SECRET_FILES = [
  /^\.env(\..*)?$/,
  /\.env$/,
  /^\.envrc$/,
  /\.(pem|key|p12|pfx|jks|keystore|ppk|kdbx|tfstate|tfvars)$/,
  /\.tfstate\./,
  /^id_(rsa|dsa|ecdsa|ed25519)/,
  /^\.(npmrc|netrc|pgpass|pypirc|git-credentials)$/,
  /^credentials\.json$/,
]
const SECRET_FOLDERS = new Set(['.ssh', '.aws', '.gnupg', '.kube'])

function looksSecret(path: string): boolean {
  const parts = path.toLowerCase().split('/')
  const file = parts[parts.length - 1] ?? ''
  return (
    parts.some((p) => SECRET_FOLDERS.has(p)) ||
    SECRET_FILES.some((pattern) => pattern.test(file))
  )
}

export function splitSecretFiles(files: SiteFile[]): {
  kept: SiteFile[]
  left: SiteFile[]
} {
  const kept: SiteFile[] = []
  const left: SiteFile[] = []
  for (const f of files) (looksSecret(f.path) ? left : kept).push(f)
  return { kept, left }
}

/**
 * The app previews belong to: a service of a multi-service or compose app has none of its own, the
 * whole group is previewed. A group with a service of its own name is an app with siblings instead.
 */
export function previewTargetOf(name: string, group?: AppGroup): string {
  const id = group?.app_id
  if (!id || id === name || group.services.some((s) => s.name === id)) {
    return name
  }
  return group.services.every((s) => s.name.startsWith(`${id}-`)) ? id : name
}

export type ImagePreviewShape =
  | { kind: 'single' }
  | { kind: 'services'; required: string[] }
  | { kind: 'compose' }
  | { kind: 'static' }

/** Which images a preview of this source takes. */
export function imagePreviewShape(
  source: GitSourceResource,
  excluded: string[] = [],
): ImagePreviewShape {
  const services = Object.entries(source.services ?? {})
  if (services.length > 0) {
    return {
      kind: 'services',
      required: services
        .filter(
          ([key, s]) => s.build.type !== 'image' && !excluded.includes(key),
        )
        .map(([key]) => key)
        .sort(),
    }
  }
  if (source.compose_path) return { kind: 'compose' }
  return source.build_type === 'static'
    ? { kind: 'static' }
    : { kind: 'single' }
}

// ref: cb9cf311e5b9
