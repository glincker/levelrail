// Mirrors the server's alias normalisation and label rules (internal/api checkAppDNSNames).

export type AliasProblem = 'empty' | 'wildcard' | 'label' | 'duplicate'

const LABEL = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/

export function normalizeAlias(raw: string): string {
  return raw.trim().toLowerCase().replace(/\.$/, '')
}

// Only syntax is checked here: the count cap, reserved names and clashes are
// runtime settings the server answers with a readable error.
export function aliasProblem(
  raw: string,
  existing: string[],
): AliasProblem | null {
  const name = normalizeAlias(raw)
  if (!name) return 'empty'
  if (name.includes('*')) return 'wildcard'
  if (!name.split('.').every((label) => LABEL.test(label))) return 'label'
  if (existing.includes(name)) return 'duplicate'
  return null
}

// ref: e6fbb604bbbc
